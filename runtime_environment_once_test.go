package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	basev1 "github.com/codefly-dev/core/generated/go/codefly/base/v1"
	runtimev1 "github.com/codefly-dev/core/generated/go/codefly/services/runtime/v1"
	"github.com/codefly-dev/core/languages"
	"github.com/codefly-dev/core/resources"
	goruntime "github.com/codefly-dev/service-go/pkg/runtime"
	goservice "github.com/codefly-dev/service-go/pkg/service"
)

// TestStartedProcessReceivesEachConfigurationVariableOnce holds that the
// service's configuration reaches its process exactly once. A started process
// receives the runner environment's entries and then Start's own, so the set
// is easy to deliver twice: Init used to put it on the runner environment and
// Start to hand it again. A core that counts every entry against the 512 KiB
// process-environment limit (before v0.19.12) then refused a service whose
// configuration was only half that size (#162).
func TestStartedProcessReceivesEachConfigurationVariableOnce(t *testing.T) {
	if !languages.HasGoRuntime(nil) {
		t.Skip("native go toolchain not available")
	}
	// When Codefly runs this suite the test binary is itself a service process
	// and holds CODEFLY__ variables of its own. They are the suite's, not ones
	// this runtime put on the runner environment, so the test starts without.
	for _, entry := range os.Environ() {
		if key, value, _ := strings.Cut(entry, "="); strings.HasPrefix(key, "CODEFLY__") {
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Setenv(key, value) })
		}
	}
	ctx := t.Context()
	ws := t.TempDir()
	write(t, filepath.Join(ws, "service.codefly.yaml"), serviceConfig)
	write(t, filepath.Join(ws, "code", "go.mod"), "module myservice\n\ngo 1.26\n")
	write(t, filepath.Join(ws, "code", "main.go"), "package main\n\nfunc main() {}\n")
	environment, err := resources.LocalEnvironment().Proto()
	if err != nil {
		t.Fatal(err)
	}

	rt := goruntime.New(goservice.New(agent))
	t.Cleanup(func() { _, _ = rt.Stop(t.Context(), &runtimev1.StopRequest{}) })
	loaded, err := rt.Load(ctx, &runtimev1.LoadRequest{
		Identity:    &basev1.ServiceIdentity{Name: "myservice", Module: "mymodule", Version: "0.0.1", WorkspacePath: ws, RelativeToWorkspace: "."},
		Environment: environment, DisableCatch: true,
	})
	if err != nil || loaded.GetStatus().GetState() != runtimev1.LoadStatus_READY {
		t.Fatalf("load: %v %v", loaded, err)
	}

	runtimeContext := resources.NewRuntimeContextNative()
	workspaceConfiguration := &basev1.Configuration{
		Origin:         resources.ConfigurationWorkspace,
		RuntimeContext: runtimeContext,
		Infos: []*basev1.ConfigurationInformation{{
			Name:                "robin",
			ConfigurationValues: []*basev1.ConfigurationValue{{Key: "chat", Value: "bound"}},
		}},
	}
	// No runner is bound beforehand, so Init creates it exactly as in production.
	init, err := rt.Init(ctx, &runtimev1.InitRequest{
		RuntimeContext:          runtimeContext,
		WorkspaceConfigurations: []*basev1.Configuration{workspaceConfiguration},
	})
	if err != nil || init.GetStatus().GetState() != runtimev1.InitStatus_READY {
		t.Fatalf("init: %v %v", init, err)
	}

	// What Start hands the process: the configuration, each key once.
	started, err := rt.EnvironmentVariables.All()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	configured := 0
	for _, env := range started {
		seen[env.Key]++
		if strings.HasPrefix(env.Key, resources.WorkspaceConfigurationPrefix+"__") {
			configured++
		}
	}
	for key, count := range seen {
		if count != 1 {
			t.Errorf("Start hands %s %d times", key, count)
		}
	}
	if configured != 1 {
		t.Fatalf("Start hands %d workspace configuration variables, want 1", configured)
	}

	// What the process inherits beneath that set: a process from the runner
	// environment, with nothing of its own, reports the environment it was given.
	dump := filepath.Join(ws, "environ")
	proc, err := rt.RunnerEnvironment.Env().NewProcess("sh", "-c", `env > "$0"`, dump)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Run(ctx); err != nil {
		t.Fatal(err)
	}
	inherited, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(inherited), "\n") {
		if strings.HasPrefix(line, "CODEFLY__") {
			t.Errorf("the runner environment carries %q, so the process would receive it twice", line)
		}
	}
}
