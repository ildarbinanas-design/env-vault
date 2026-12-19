//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestPassImportUnicodeServices(t *testing.T) {
	const nfc, nfd = "Équipe", "E\u0301quipe"
	newTransferEnv(t)
	dir := t.TempDir()
	single, pair := filepath.Join(dir, "one.evb"), filepath.Join(dir, "two.evb")
	setSecret(t, "probe", testutil.EphemeralValue(t), "--service", nfd)
	mustRunCLI(t, "", transferPassphrase, "export", "--out", single, "--with-service", nfd)
	setSecret(t, "probe", testutil.EphemeralValue(t), "--service", nfc)
	mustRunCLI(t, "", transferPassphrase, "export", "--out", pair, "--with-service", nfc, "--with-service", nfd)
	root := passStub(t)
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gpg-id"), []byte("recipient-id"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, policy := range []string{"fail", "skip", "overwrite"} {
		args := []string{"--json", "import", pair, "--on-conflict", policy}
		code, out, _ := runCLI(t, "", transferPassphrase, append(args, "--dry-run")...)
		if runtime.GOOS != "darwin" {
			if code != 0 || strings.Count(out, `"action":"created"`) != 2 || !strings.Contains(out, nfc) || !strings.Contains(out, nfd) {
				t.Fatal("distinct new entries lost their original spellings")
			}
			continue
		}
		if code != 5 {
			t.Fatal("macOS preflight accepted canonically equivalent destinations")
		}
		assertErrorCode(t, out, "BUNDLE_INVALID")
		code, out, _ = runCLI(t, "", transferPassphrase, args...)
		if code != 5 {
			t.Fatal("macOS import accepted canonically equivalent destinations")
		}
		assertErrorCode(t, out, "BUNDLE_INVALID")
	}

	// A single entry still follows the physical file's conflict policy.
	entryDir := filepath.Join(root, "env-vault", nfc)
	if err := os.MkdirAll(entryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(entryDir, "probe.gpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(root, "env-vault", nfd, "probe.gpg"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	alias := err == nil
	for _, policy := range []string{"fail", "skip", "overwrite"} {
		if alias && runtime.GOOS == "darwin" {
			code, out, _ := runCLI(t, "", transferPassphrase, "--json", "import", pair, "--on-conflict", policy)
			if code != 5 {
				t.Fatal("duplicate existing destination reached conflict handling")
			}
			assertErrorCode(t, out, "BUNDLE_INVALID")
		}
		code, out, _ := runCLI(t, "", transferPassphrase, "--json", "import", single, "--dry-run", "--on-conflict", policy)
		if alias && policy == "fail" {
			if code != 2 {
				t.Fatal("existing file missed under equivalent Unicode service")
			}
			assertErrorCode(t, out, "SECRET_EXISTS")
			continue
		}
		want := "created"
		if alias {
			want = map[string]string{"skip": "skipped", "overwrite": "overwritten"}[policy]
		}
		if code != 0 || !strings.Contains(out, `"action":"`+want+`"`) || !strings.Contains(out, nfd) {
			t.Fatal("incorrect Unicode conflict handling or changed spelling")
		}
	}
}

func TestPassImportRespectsFilesystemIdentity(t *testing.T) {
	newTransferEnv(t)
	dir := t.TempDir()
	single, pair := filepath.Join(dir, "one.evb"), filepath.Join(dir, "two.evb")
	setSecret(t, "nested/probe", testutil.EphemeralValue(t))
	mustRunCLI(t, "", transferPassphrase, "export", "--out", single)
	setSecret(t, "Nested/Probe", testutil.EphemeralValue(t))
	mustRunCLI(t, "", transferPassphrase, "export", "--out", pair)
	root := passStub(t)
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gpg-id"), []byte("recipient-id"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(root, ".GPG-ID"))
	fold := err == nil
	if !fold && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	// Both targets are initially absent. A collision must be caught before
	// any write, even if the policy otherwise allows overwrites.
	for _, policy := range []string{"fail", "skip", "overwrite"} {
		for _, dry := range []bool{true, false} {
			if !fold && !dry {
				continue // The stub must never receive a write.
			}
			args := []string{"--json", "import", pair, "--on-conflict", policy}
			if dry {
				args = append(args, "--dry-run")
			}
			code, out, _ := runCLI(t, "", transferPassphrase, args...)
			if fold {
				if code != 5 {
					t.Fatal("case aliases were not rejected before writes")
				}
				assertErrorCode(t, out, "BUNDLE_INVALID")
			} else if code != 0 || strings.Count(out, `"action":"created"`) != 2 {
				t.Fatal("distinct new entries were not both planned")
			}
		}
	}
	entryDir := filepath.Join(root, "env-vault", secretstore.DefaultService, "Nested")
	if err := os.MkdirAll(entryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(entryDir, "Probe.gpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, policy := range []string{"fail", "skip", "overwrite"} {
		for _, dry := range []bool{true, false} {
			if !dry && (!fold || policy == "overwrite") {
				continue
			}
			args := []string{"--json", "import", single, "--on-conflict", policy}
			if dry {
				args = append(args, "--dry-run")
			}
			code, out, _ := runCLI(t, "", transferPassphrase, args...)
			if fold && policy == "fail" {
				if code != 2 {
					t.Fatal("default import ignored existing alias")
				}
				assertErrorCode(t, out, "SECRET_EXISTS")
				continue
			}
			action := "created"
			if fold {
				action = map[string]string{"skip": "skipped", "overwrite": "overwritten"}[policy]
			}
			if code != 0 || !strings.Contains(out, `"action":"`+action+`"`) {
				t.Fatal("import plan does not match filesystem identity")
			}
		}
	}
}
