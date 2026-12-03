# The Go runtime image: the container a Go service is built and run in when
# the runtime context is "container" (local runs). It is the official Go
# Alpine image plus the tools the runners reach for, pinned so the build
# reproduces the digest in ../runtime-image.json byte for byte.
#
# Move Go here (GO_IMAGE), re-lock, tag runtime-v<n>; the Runtime image
# workflow publishes ghcr.io/codefly-dev/service-go-runtime at that digest.
ARG GO_IMAGE=golang:1.27.4-alpine3.23@sha256:146e3b9c7c1e2ec3d3f5348c8a686151a75e1976e50efac9fc022ebe446a9a82
ARG SOURCE_DATE_EPOCH=0

FROM ${GO_IMAGE} AS runtime

# The image's Go is the Go that builds. A module whose go directive is newer
# than it fails here, in the open, rather than every fresh container
# downloading a toolchain first.
ENV GOTOOLCHAIN=local

# busybox, busybox-binsh, ssl_client, libcrypto3 and libssl3 are already in the
# base image; they are named so the base's revisions (busybox 1.37.0-r30,
# OpenSSL 3.5.9-r0) are replaced by the ones that fix CVE-2026-140044,
# CVE-2026-107494 and CVE-2026-124709.
#
# Upgrading busybox runs its post-upgrade script, which adds the klogd account,
# and adduser stamps /etc/shadow with the day it ran (days since the epoch).
# Left there, the image digest would change at every UTC midnight and the
# lock could never hold. The sed clears that field, which is how the base
# image's own accounts are recorded (no password ageing).
RUN apk add --no-cache \
    bash=5.3.3-r1 \
    busybox=1.37.0-r31 \
    busybox-binsh=1.37.0-r31 \
    curl=8.23.0-r0 \
    git=2.52.1-r0 \
    jq=1.8.2-r0 \
    libcrypto3=3.5.10-r0 \
    libssl3=3.5.10-r0 \
    procps-ng=4.0.5-r0 \
    ssl_client=1.37.0-r31 \
    tzdata=2026f-r0 && \
    sed -i -E 's/^([^:]*:[^:]*):[0-9]+:/\1::/' /etc/shadow && \
    rm -f /var/log/apk.log

LABEL org.opencontainers.image.source="https://github.com/codefly-dev/service-go"

WORKDIR /workspace
