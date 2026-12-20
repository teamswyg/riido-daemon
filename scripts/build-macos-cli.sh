#!/usr/bin/env bash
# Keep the local signing input and CI rebuild byte-comparable.
set -euo pipefail
arch="${1:?architecture required}"
version="${2:?version required}"
out="${3:?output required}"
[[ "$arch" = arm64 || "$arch" = amd64 ]] && [[ "$version" =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]] || exit 1
flags="-s -w -buildid= -X main.binaryVersion=$version -X github.com/teamswyg/riido-daemon/internal/userauth.rollingClient=mac-v1"
case "${RIIDO_CLI_DEFAULT_PROFILE:-}" in
  "") ;;
  staging) flags="$flags -X github.com/teamswyg/riido-daemon/internal/cliconfig.buildDefaultProfile=staging" ;;
  *) exit 1 ;;
esac
CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" GOAMD64=v1 GOARM64=v8.0 GOFLAGS='' GOWORK=off go build \
  -buildvcs=false -trimpath -ldflags "$flags" -o "$out" ./cmd/riido
