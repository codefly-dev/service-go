package main

import (
	"context"
	"github.com/codefly-dev/core/readiness"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	basev1 "github.com/codefly-dev/core/generated/go/codefly/base/v1"
	builderv1 "github.com/codefly-dev/core/generated/go/codefly/services/builder/v1"
	"github.com/codefly-dev/core/resources"
	gobuilder "github.com/codefly-dev/service-go/pkg/builder"
	goservice "github.com/codefly-dev/service-go/pkg/service"
)

// Create through the real Builder RPC, allocate the declared endpoint and
// run the emitted service at that address. A hand-injected endpoint would
// conceal a factory that emitted an HTTP server without declaring one.
func TestGeneratedServiceRunsAtResolvedAddress(t *testing.T) {
	workspace := t.TempDir()
	write(t, filepath.Join(workspace, "service.codefly.yaml"), serviceConfig)
	builder := gobuilder.New(goservice.New(agent), gobuilder.BuildConfig{FactoryFS: factoryFS, BuilderFS: builderFS, DeploymentFS: deploymentFS, Requirements: requirements})
	builderClient := grpcBuilderClient(t, builder)
	loaded, err := builderClient.Load(t.Context(), &builderv1.LoadRequest{Identity: &basev1.ServiceIdentity{Name: "myservice", Module: "mymodule", Version: "0.0.1", WorkspacePath: workspace, RelativeToWorkspace: "."}, CreationMode: &builderv1.CreationMode{}})
	if err != nil || loaded.GetState().GetState() != builderv1.LoadStatus_READY {
		t.Fatalf("load: %v %v", loaded, err)
	}
	created, err := builderClient.Create(t.Context(), &builderv1.CreateRequest{})
	if err != nil || created.GetState().GetState() != builderv1.CreateStatus_CREATED {
		t.Fatalf("create: %v %v", created, err)
	}
	declared, err := resources.LoadServiceFromDir(t.Context(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(created.GetEndpoints()) != 1 || len(declared.Endpoints) != 1 || declared.Endpoints[0].API != "http" || declared.Endpoints[0].Visibility != resources.VisibilityPrivate {
		t.Fatalf("factory must declare the generated private HTTP endpoint: %v %v", created.GetEndpoints(), declared.Endpoints)
	}
	endpoint := resources.EndpointInformationFromProto(created.Endpoints[0])
	binary := filepath.Join(t.TempDir(), "service")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = filepath.Join(workspace, "code")
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build scaffold: %v\n%s", err, out)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	var environment []string
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "CODEFLY") {
			environment = append(environment, variable)
		}
	}
	environment = append(environment, resources.ModulePrefix+"=mymodule", resources.ServicePrefix+"=myservice", "CODEFLY__ENVIRONMENT=local")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, binary)
	run.Dir = workspace
	run.Env = append(environment, resources.EndpointAsEnvironmentVariableKey(endpoint)+"=http://"+address)
	output, err := os.CreateTemp(t.TempDir(), "process-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	run.Stdout, run.Stderr = output, output
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = run.Wait() }()
	probe := resources.Probe{Kind: resources.ProbeKindHTTP, Path: "/health", Statuses: []string{"200"}, Timeout: "1s"}
	wire, err := probe.Proto(endpoint.API)
	if err != nil {
		t.Fatal(err)
	}
	requirement := &resources.ReadinessRequirement{Probe: wire, Endpoint: endpoint.Name, API: endpoint.API}
	for {
		result := readiness.Check(ctx, requirement, readiness.Target{Address: address})
		if result.GetOutcome() == basev1.ProbeOutcome_PROBE_OUTCOME_PASSED {
			break
		}
		if ctx.Err() != nil || result.GetFailureKind() == basev1.ProbeFailureKind_PROBE_FAILURE_KIND_UNEXPECTED_STATUS {
			data, _ := os.ReadFile(output.Name())
			t.Fatalf("scaffold health check failed: %v\n%s", result, data)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// With no composition workspace, an absent carrier must refuse startup.
	// The SDK owns the separate local-workspace fallback.
	missing := exec.CommandContext(ctx, binary)
	missing.Dir = run.Dir
	missing.Env = environment
	if out, err := missing.CombinedOutput(); err == nil || !strings.Contains(string(out), "cannot resolve this service's http address") {
		t.Fatalf("missing carrier must refuse: %v\n%s", err, out)
	}
}
