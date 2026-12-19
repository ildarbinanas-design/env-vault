package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/config"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/output"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

// Keep even the unmasked test values in memory behind the test backend gate.
type execMaskStore struct {
	secretstore.Store
	values map[string]string
}

func (s execMaskStore) Get(_ context.Context, _, name string) ([]byte, error) {
	value, ok := s.values[name]
	if !ok {
		return nil, secretstore.ErrNotFound
	}
	return []byte(value), nil
}

func TestExecMask(t *testing.T) {
	setupExecMetadata(t)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.Empty()
	cfg.Profiles["dev"] = config.Profile{Secrets: []config.SecretMapping{
		{Name: "profile", Env: "MASK_PROFILE", Required: true},
	}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		noMask   bool
		childArg string
	}{
		{"default", false, "plain"},
		{"child flag", false, "--no-mask"},
		{"opt out", true, "plain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{"profile": testutil.EphemeralValue(t), "direct": testutil.EphemeralValue(t)}
			var stdout, stderr bytes.Buffer
			app := newApp(strings.NewReader(""), &stdout, &stderr)
			app.currentEnv = []string{"MASK_PARENT=inherited"}
			app.wrapStore = func(base secretstore.Store) secretstore.Store { return execMaskStore{base, values} }
			path := filepath.Join(t.TempDir(), "metadata.json")
			args := []string{"--config", cfgPath, "--output", path, "exec", "dev", "--secret", "direct:MASK_DIRECT"}
			profile, direct := "[REDACTED]", "[REDACTED]"
			if tc.noMask {
				args = append(args, "--no-mask")
				profile, direct = values["profile"], values["direct"]
			}
			args = append(args, "--", os.Args[0], "-test.run=^TestExecMaskChild$", "--", "exec-mask-child", tc.childArg)
			if code := app.run(args); code != 7 {
				t.Fatalf("child status = %d, want 7", code)
			}
			if stdout.String() != tc.childArg+":"+profile+"/"+direct+"/inherited\n" {
				t.Error("unexpected child argument or stdout masking")
			}
			if stderr.String() != "err:"+direct+"/"+profile {
				t.Error("unexpected stderr masking")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range values {
				testutil.AssertNotContains(t, "exec metadata", string(raw), value)
			}
			var env output.Envelope
			if json.Unmarshal(raw, &env) != nil || env.OK || env.Command != "exec" ||
				env.Error == nil || env.Error.Code != apperrors.CodeCommandFailed {
				t.Fatal("expected failed exec metadata")
			}
			if data, _ := env.Data.(map[string]any); data["exit_code"] != float64(7) || data["secret_count"] != float64(2) {
				t.Error("incorrect exit code or secret count in metadata")
			}
		})
	}
}

func TestExecMaskChild(t *testing.T) {
	if len(os.Args) != 5 || os.Args[2] != "--" || os.Args[3] != "exec-mask-child" || os.Getenv("MASK_PARENT") != "inherited" {
		return
	}
	profile, direct := os.Getenv("MASK_PROFILE"), os.Getenv("MASK_DIRECT")
	fmt.Fprintf(os.Stdout, "%s:%s/%s/%s\n", os.Args[4], profile, direct, os.Getenv("MASK_PARENT"))
	fmt.Fprintf(os.Stderr, "err:%s/%s", direct, profile)
	os.Exit(7)
}

func TestExecMaskSharedDestination(t *testing.T) {
	setupExecMetadata(t)
	value := testutil.EphemeralValue(t)
	var dst bytes.Buffer
	app := newApp(strings.NewReader(""), &dst, &dst)
	app.currentEnv = []string{"MASK_PARENT=inherited"}
	app.wrapStore = func(base secretstore.Store) secretstore.Store {
		return execMaskStore{base, map[string]string{"value": value, "empty": ""}}
	}
	code := app.run([]string{"exec", "--secret", "value:MASK_PROFILE", "--secret", "value:MASK_DIRECT",
		"--secret", "empty:MASK_EMPTY", "--", os.Args[0], "-test.run=^TestExecMaskChild$", "--", "exec-mask-child", "plain"})
	testutil.AssertNotContains(t, "combined streams", dst.String(), value)
	if code != 7 || strings.Count(dst.String(), "[REDACTED]") != 4 {
		t.Fatal("expected four masked values and the original child status")
	}
}

func TestExecMaskChildEnvironmentEncoding(t *testing.T) {
	setupExecMetadata(t)
	// Windows builds a UTF-16 environment, replacing each invalid UTF-8
	// byte. On Unix the same child receives the original bytes instead.
	value := testutil.EphemeralValue(t) + "\xff\xfe" + testutil.EphemeralValue(t)
	var dst bytes.Buffer
	app := newApp(strings.NewReader(""), &dst, &dst)
	app.currentEnv = []string{"MASK_PARENT=inherited"}
	app.wrapStore = func(base secretstore.Store) secretstore.Store {
		return execMaskStore{base, map[string]string{"value": value}}
	}
	code := app.run([]string{"exec", "--secret", "value:MASK_PROFILE", "--secret", "value:MASK_DIRECT",
		"--", os.Args[0], "-test.run=^TestExecMaskChild$", "--", "exec-mask-child", "plain"})
	if code != 7 || strings.Count(dst.String(), "[REDACTED]") != 4 {
		t.Fatal("child-visible value escaped the filter")
	}
}

func TestExecMissingCommandBeforeStore(t *testing.T) {
	setupExecMetadata(t)
	for _, args := range [][]string{
		{"exec", "--secret", "absent:MASKED", "--"},
		{"exec", "--secret", "absent:MASKED", "--", ""},
		{"--dry-run", "exec", "--secret", "absent:MASKED", "--"},
		{"--dry-run", "exec", "missing-profile", "--", ""},
	} {
		var stdout, stderr bytes.Buffer
		app := newApp(strings.NewReader(""), &stdout, &stderr)
		opened := false
		app.wrapStore = func(s secretstore.Store) secretstore.Store { opened = true; return s }
		code := app.run(args)
		if opened || code != apperrors.ExitUsage || !strings.Contains(stderr.String(), "code=USAGE") {
			t.Errorf("empty command %q: store opened=%t status=%d, want no access and USAGE", args, opened, code)
		}
	}
}
