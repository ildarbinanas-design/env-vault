#!/bin/sh
set -eu

# Reports known vulnerabilities that env-vault's code reaches, in its
# dependencies and in the standard library of the Go toolchain that runs the
# check. CI runs it with the exact Go version from go.mod, the one release.yml
# builds with. Each run analyzes the host build. CI runs on all three OSes.
tool_version="v1.8.0"
tool_dir="$(mktemp -d)"

cleanup() {
  rm -rf "$tool_dir"
}
trap cleanup EXIT HUP INT TERM

gobin="$tool_dir"
scanner="$tool_dir/govulncheck"
if [ "$(go env GOHOSTOS)" = windows ]; then
  gobin="$(cygpath -w "$tool_dir")"
  scanner="$scanner.exe"
fi

GOBIN="$gobin" go install "golang.org/x/vuln/cmd/govulncheck@${tool_version}"
"$scanner" ./...

echo "vulnerability check passed with govulncheck ${tool_version}"
