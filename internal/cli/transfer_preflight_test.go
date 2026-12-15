package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/bundle"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore/teststore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func TestExportRejectsAmbiguousServiceBeforeStore(t *testing.T) {
	newTransferEnv(t)
	for _, list := range []string{"", "lab ", " lab", "lab ,other", "x,\" lab\"", "lab\nother", "lab,", "lab\u00a0", "lab,\tother"} {
		for _, dry := range []bool{false, true} {
			var out, diag bytes.Buffer
			input := &unreadInput{}
			app := newApp(input, &out, &diag)
			app.wrapStore = func(secretstore.Store) secretstore.Store {
				t.Fatal("invalid selector opened a store")
				return nil
			}
			args := []string{"export", "--out", filepath.Join(t.TempDir(), "out.evb"), "--with-services", "valid", "--with-services", list}
			if dry {
				args = append(args, "--dry-run")
			}
			if code := app.run(args); code != 2 || input.reads != 0 {
				t.Fatalf("invalid selector %q: exit=%d, reads=%d", list, code, input.reads)
			}
			assertErrorCode(t, diag.String(), "USAGE")
		}
	}
}

func TestExportExactServiceRoundTrip(t *testing.T) {
	env := newTransferEnv(t)
	path := filepath.Join(t.TempDir(), "exact.evb")
	want := map[string]string{}
	args := []string{"--json", "export", "--out", path}
	for _, service := range []string{secretstore.DefaultService, "lab ", " lab", "lab,one"} {
		want[service] = testutil.EphemeralValue(t)
		setSecret(t, "same", want[service], "--service", service)
		args = append(args, "--with-service", service)
	}
	setSecret(t, "same", testutil.EphemeralValue(t), "--service", "lab")
	args = append(args, "--with-service", "lab ")
	for _, dry := range []bool{true, false} {
		invocation := args
		if dry {
			invocation = append(invocation, "--dry-run")
		}
		data := decodeEnvelope(t, mustRunCLI(t, "", transferPassphrase, invocation...)).Data
		if data["secret_count"] != float64(len(want)) || data["dry_run"] != dry {
			t.Fatal("incorrect exact service selection")
		}
		for _, row := range data["secrets"].([]any) {
			if _, ok := want[row.(map[string]any)["service"].(string)]; !ok {
				t.Fatal("included unintended service")
			}
		}
	}
	env.useFreshStore(t)
	mustRunCLI(t, "", transferPassphrase, "import", path)
	if _, exists := storedValue(t, "lab", "same"); exists {
		t.Fatal("export included unpadded neighbour")
	}
	for service, value := range want {
		if got, exists := storedValue(t, service, "same"); !exists || string(got) != value {
			t.Fatal("exact service did not round-trip")
		}
	}
}

func TestVerifyOnlyIsIndependentOfDestination(t *testing.T) {
	newTransferEnv(t)
	path := filepath.Join(t.TempDir(), "archive.evb")
	v := testutil.EphemeralValue(t)
	setSecret(t, "disposable-name", v, "--service", "team/ci")
	mustRunCLI(t, "", transferPassphrase, "export", "--out", path, "--with-service", "team/ci")
	// The same identity already exists. The pass backend also rejects this
	// service. Neither fact affects the offline integrity check.
	for _, backend := range []string{"test", "pass", "unsupported"} {
		t.Run(backend, func(t *testing.T) {
			if backend != "test" {
				setBackendGate(t, backendGateCase{backend: backend})
			}
			var out, diag bytes.Buffer
			app := newApp(&unreadInput{}, &out, &diag)
			app.wrapStore = func(secretstore.Store) secretstore.Store { t.Fatal("verification opened a store"); return nil }
			app.passphraseReader = func(string) ([]byte, error) { return []byte(transferPassphrase), nil }
			meta := filepath.Join(t.TempDir(), "meta.json")
			if code := app.run([]string{"--jsonl", "--quiet", "--output", meta, "import", "--verify-only", path}); code != 0 {
				t.Fatalf("verification exit=%d", code)
			}
			raw, err := os.ReadFile(meta)
			if err != nil || !bytes.Equal(raw, out.Bytes()) || diag.Len() != 0 {
				t.Fatal("verification metadata mismatch")
			}
			for _, disallowed := range []string{v, transferPassphrase, "team/ci", "disposable-name", path} {
				testutil.AssertNotContains(t, "verification", out.String(), disallowed)
			}
			env := decodeEnvelope(t, out.String())
			if !env.OK || env.Command != "import" || len(env.Data) != 3 || env.Data["verify_only"] != true || env.Data["version"] != float64(bundle.Version) || env.Data["secret_count"] != float64(1) {
				t.Fatal("unexpected verification summary")
			}
		})
	}
	if got := mustRunCLI(t, "", transferPassphrase, "import", path, "--verify-only"); !strings.Contains(got, "verified") || strings.Contains(got, "disposable-name") {
		t.Fatal("unexpected human verification summary")
	}
	if got := mustRunCLI(t, "", transferPassphrase, "--quiet", "import", path, "--verify-only"); got != "" {
		t.Fatal("quiet verification printed output")
	}
	code, _, diag := runCLI(t, "", testutil.EphemeralValue(t), "import", path, "--verify-only")
	if code != 5 {
		t.Fatalf("authentication exit=%d", code)
	}
	assertErrorCode(t, diag, "BUNDLE_AUTH_FAILED")
}

func TestVerifyOnlyRejectsConflictsAndInvalidGateBeforeInput(t *testing.T) {
	newTransferEnv(t)
	path := filepath.Join(t.TempDir(), "container.evb")
	setSecret(t, "check", testutil.EphemeralValue(t))
	mustRunCLI(t, "", transferPassphrase, "export", "--out", path)
	for _, flags := range [][]string{{"--dry-run"}, {"--on-conflict", "fail"}, {"--on-conflict", "skip"}, nil} {
		want, kind := 2, "USAGE"
		if flags == nil {
			t.Setenv(teststore.AllowEnv, "")
			want, kind = 4, "BACKEND_UNAVAILABLE"
		}
		var out, diag bytes.Buffer
		input := &unreadInput{}
		app := newApp(input, &out, &diag)
		if code := app.run(append([]string{"import", "--verify-only", path}, flags...)); code != want || input.reads != 0 {
			t.Fatalf("exit=%d, input reads=%d", code, input.reads)
		}
		assertErrorCode(t, diag.String(), kind)
	}
}
