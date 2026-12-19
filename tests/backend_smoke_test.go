package tests

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func TestBackendSmokeOutputScan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a Unix shell")
	}
	// Execute only the final check. No native backend setup or CLI invocation.
	script := readFile(t, "../scripts/backend-smoke.sh")
	start := strings.LastIndex(script, "\nif printf ")
	if start < 0 {
		t.Fatal("cannot find backend smoke scan")
	}
	const setup = `set -euo pipefail
out=$PWD
read -r first
read -r second
read -r diagnostic
limit_values=()
failures=0
fail() { failures=$((failures + 1)); echo "$@"; }
printf '%s' "$diagnostic" > probe.err
`
	for _, tc := range []struct {
		name, prepare, want string
		success             bool
	}{
		{"clean", "", "backend smoke passed", true},
		{"match", `printf '%s' "$second" > probe.out`, "a stored value appeared", false},
		{"limit match", `limit_values=("$diagnostic")`, "a stored value appeared", false},
		{"scanner error", `out="$PWD/missing"`, "could not scan", false},
		{"failed command", `failures=1; failed_labels=(probe)`, "backend smoke failed", false},
		{"failed command and scan", `failures=1; failed_labels=(probe); grep() { cat >/dev/null; return 2; }`, "could not scan", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := []string{testutil.EphemeralValue(t), testutil.EphemeralValue(t), testutil.EphemeralValue(t)}
			cmd := exec.Command("bash", "-c", setup+tc.prepare+script[start:])
			cmd.Dir = t.TempDir()
			cmd.Stdin = strings.NewReader(strings.Join(values, "\n") + "\n")
			output, err := cmd.CombinedOutput()
			for _, value := range values {
				testutil.AssertNotContains(t, "smoke diagnostics", string(output), value)
			}
			if (err == nil) != tc.success || !strings.Contains(string(output), tc.want) {
				t.Fatalf("smoke result %v, expected success=%v and %q", err, tc.success, tc.want)
			}
		})
	}
}
