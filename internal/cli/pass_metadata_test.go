//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

// Scope both the executable and the directory. The stub marks any invocation,
// discards input and refuses the operation. Only metadata calls should occur.
func passStub(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	store := filepath.Join(root, "store")
	setBackendGate(t, backendGateCase{backend: "pass"})
	t.Setenv("HOME", root)
	t.Setenv("PATH", root)
	t.Setenv("PASSWORD_STORE_DIR", store)
	t.Setenv("PASSWORD_STORE_KEY", "")
	called := filepath.Join(root, "called")
	t.Setenv("PASS_STUB_CALLED", called)
	if err := os.WriteFile(filepath.Join(root, "pass"), []byte("#!/bin/sh\n: > \"$PASS_STUB_CALLED\"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(called); !os.IsNotExist(err) {
			t.Error("metadata check invoked pass")
		}
	})
	return store
}

func TestPassMissingDirectoryIsUnavailable(t *testing.T) {
	newTransferEnv(t)
	setSecret(t, "probe", testutil.EphemeralValue(t))
	container := filepath.Join(t.TempDir(), "vault.evb")
	mustRunCLI(t, "", transferPassphrase, "export", "--out", container)
	store := passStub(t)
	for _, args := range [][]string{{"secret", "list"}, {"secret", "check", "probe"}, {"import", "--dry-run", container}} {
		code, out, _ := runCLI(t, "", transferPassphrase, append([]string{"--json"}, args...)...)
		if code != 4 || !strings.Contains(out, secretstore.PassBackendRemediation) {
			t.Fatal("missing password store did not report the pass remediation")
		}
		assertErrorCode(t, out, "BACKEND_UNAVAILABLE")
	}
	doctor := decodeEnvelope(t, mustRunCLI(t, "", "", "--json", "doctor"))
	if len(doctor.Warnings) == 0 {
		t.Fatal("doctor did not warn about a missing pass store")
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatal("readiness checks created a password store")
	}
}
