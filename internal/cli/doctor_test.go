package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/config"
	"github.com/ildarbinanas-design/env-vault/internal/output"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore/teststore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

// Only metadata methods are available. Model a backend like WinCred where
// the spelling in a profile may differ from the stored record's name.
type doctorStore struct {
	secretstore.Store
	failAt string
	calls  []string
}

func (s *doctorStore) Exists(_ context.Context, service, name string) (bool, error) {
	s.calls = append(s.calls, name)
	if service != secretstore.DefaultService || name == s.failAt {
		return false, secretstore.ErrTimeout
	}
	return strings.EqualFold(name, "available"), nil
}

func (s *doctorStore) List(_ context.Context, service string) ([]secretstore.Metadata, error) {
	s.calls = append(s.calls, "list")
	if service != secretstore.DefaultService || s.failAt == "list" {
		return nil, secretstore.ErrUnavailable
	}
	return []secretstore.Metadata{{Name: "available", Service: service}}, nil
}

func doctorConfig(t *testing.T, mappings ...config.SecretMapping) string {
	t.Helper()
	setupTestBackend(t)
	cfg := config.Empty()
	cfg.Profiles["dev"] = config.Profile{Secrets: mappings}
	path := filepath.Join(t.TempDir(), "doctor.yaml")
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoctorProfileReport(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failAt    string
		invalid   bool
		required  bool
		collision bool
		exit      int
		code      string
	}{
		{name: "system targets and optional absence are advisory"},
		{name: "inherited empty target", collision: true, exit: 2, code: "ENV_COLLISION"},
		{name: "multiple missing and collision", required: true, collision: true, exit: 3, code: "MISSING_SECRET"},
		{name: "partial metadata failure", failAt: "second", required: true, collision: true, exit: 4, code: "BACKEND_UNAVAILABLE"},
		{name: "incomplete backend gate", invalid: true, required: true, exit: 4, code: "BACKEND_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := doctorConfig(t,
				config.SecretMapping{Name: "AVAILABLE", Env: "PaTh", Required: true},
				config.SecretMapping{Name: "first", Env: "ONE", Required: tc.required},
				config.SecretMapping{Name: "second", Env: "TWO", Required: tc.required},
				config.SecretMapping{Name: "third", Env: "THREE"},
				config.SecretMapping{Name: "AVAILABLE", Env: "home", Required: true},
			)
			if tc.invalid {
				t.Setenv(teststore.AllowEnv, "")
			}
			store := &doctorStore{failAt: tc.failAt}
			var stdout, stderr bytes.Buffer
			app := newApp(strings.NewReader(""), &stdout, &stderr)
			app.wrapStore = func(secretstore.Store) secretstore.Store { return store }
			sentinel := testutil.EphemeralValue(t)
			app.currentEnv = []string{"OTHER=" + sentinel}
			if tc.collision {
				app.currentEnv = append(app.currentEnv, "oNe=", "tWo="+sentinel)
			}
			meta := filepath.Join(t.TempDir(), "meta.json")
			exit := app.run([]string{"--jsonl", "--output", meta, "--config", path, "doctor", "--profile", "dev"})
			testutil.AssertNotContains(t, "doctor stdout", stdout.String(), sentinel)
			testutil.AssertNotContains(t, "doctor stderr", stderr.String(), sentinel)
			if exit != tc.exit || stderr.Len() != 0 || bytes.Count(stdout.Bytes(), []byte("\n")) != 1 {
				t.Fatalf("exit=%d, stderr bytes=%d, expected one JSONL report", exit, stderr.Len())
			}
			raw, err := os.ReadFile(meta)
			if err != nil || !bytes.Equal(raw, stdout.Bytes()) {
				t.Fatal("metadata must match the complete stdout report")
			}
			var result struct {
				OK      bool
				Command string
				Data    output.ProfileReport
				Error   *output.ErrorObject
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			report := result.Data
			if result.Command != "doctor" || result.OK != (exit == 0) || report.Ready != result.OK ||
				report.ConfigPath != path || !report.ConfigExists || report.Profile != "dev" ||
				report.BackendAvailable != (exit != 4) || len(report.Mappings) != 5 {
				t.Fatal("wrong report status or scope")
			}
			if exit == 0 && result.Error != nil || exit != 0 && (result.Error == nil || result.Error.Code != tc.code || result.Error.Remediation == "") {
				t.Fatal("wrong error envelope")
			}
			for i, m := range report.Mappings {
				system := i == 0 || i == 4
				collision := tc.collision && (i == 1 || i == 2)
				presence := "missing"
				if exit == 4 {
					presence = "unknown"
				} else if system {
					presence = "present"
				}
				if m.SystemTarget != system || m.EnvCollision != collision || m.Presence != presence ||
					m.Required != (system || tc.required && i != 3) {
					t.Fatalf("wrong finding at index %d", i)
				}
			}
			wantCalls := []string{"AVAILABLE", "first", "second", "third"}
			if tc.invalid {
				wantCalls = nil
			} else if tc.failAt != "" {
				wantCalls = wantCalls[:3]
			}
			if !slices.Equal(store.calls, wantCalls) {
				t.Fatal("unexpected metadata access or retry")
			}
			if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
				t.Fatal("profile diagnostic acquired a config lock")
			}
		})
	}
}

func TestDoctorProfileInvalidSelectionBeforeStore(t *testing.T) {
	path := doctorConfig(t)
	for name, code := range map[string]string{"": "USAGE", "unknown": "PROFILE_NOT_FOUND"} {
		var stdout, stderr bytes.Buffer
		app := newApp(strings.NewReader(""), &stdout, &stderr)
		app.wrapStore = func(secretstore.Store) secretstore.Store {
			t.Fatal("invalid selection opened a store")
			return nil
		}
		exit := app.run([]string{"--json", "--config", path, "doctor", "--profile=" + name})
		var env output.Envelope
		if exit != 2 || json.Unmarshal(stdout.Bytes(), &env) != nil || env.OK || env.Data != nil || env.Error == nil || env.Error.Code != code {
			t.Fatalf("invalid selection should give %s without report data", code)
		}
	}
}

func TestDoctorEmptyProfileAndPlainDoctor(t *testing.T) {
	path := doctorConfig(t)
	for _, profile := range []bool{false, true} {
		var stdout, stderr bytes.Buffer
		app := newApp(strings.NewReader(""), &stdout, &stderr)
		store := &doctorStore{failAt: "list"}
		app.wrapStore = func(secretstore.Store) secretstore.Store { return store }
		args := []string{"--config", path, "doctor"}
		if profile {
			args = append(args, "--profile", "dev", "--quiet")
		}
		exit := app.run(args)
		if !slices.Equal(store.calls, []string{"list"}) {
			t.Fatal("expected one metadata listing")
		}
		if profile {
			if exit != 4 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "available=false\ncode=BACKEND_UNAVAILABLE\n") {
				t.Fatal("empty profile did not report unavailable backend")
			}
		} else if exit != 0 || stderr.Len() != 0 || stdout.String() != "doctor: ok\nwarning: secret backend unavailable\n" {
			t.Fatal("plain doctor must keep its warning-only output")
		}
	}
}

func TestDoctorProfileHuman(t *testing.T) {
	for _, required := range []bool{false, true} {
		path := doctorConfig(t, config.SecretMapping{Name: "absent", Env: "HOME", Required: required})
		var stdout, stderr bytes.Buffer
		app := newApp(strings.NewReader(""), &stdout, &stderr)
		app.currentEnv = nil
		args := []string{"--config", path, "doctor", "--profile", "dev"}
		if required {
			args = append(args, "--quiet")
		}
		exit := app.run(args)
		if required {
			if exit != 3 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "absent:HOME required missing, system target\ncode=MISSING_SECRET\n") {
				t.Fatal("blocking findings should precede the diagnostic on stderr")
			}
		} else if exit != 0 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "ready=true") || !strings.Contains(stdout.String(), "absent:HOME optional missing, system target") {
			t.Fatal("optional absence should be advisory")
		}
	}
}

func TestDoctorProfileMetadataWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		required bool
		exit     int
		code     string
	}{
		{false, 1, "RUNTIME_ERROR"},
		{true, 3, "MISSING_SECRET"},
	} {
		path := doctorConfig(t, config.SecretMapping{Name: "absent", Env: "MAPPED", Required: tc.required})
		var stdout, stderr bytes.Buffer
		app := newApp(strings.NewReader(""), &stdout, &stderr)
		app.currentEnv = nil
		exit := app.run([]string{"--json", "--verbose", "--output", t.TempDir(), "--config", path, "doctor", "--profile", "dev"})
		var env output.Envelope
		if exit != tc.exit || json.Unmarshal(stdout.Bytes(), &env) != nil || env.OK || env.Error == nil || env.Error.Code != tc.code {
			t.Fatalf("expected %s on metadata failure", tc.code)
		}
		if (env.Data != nil) != tc.required || !strings.Contains(stderr.String(), "OUTPUT_WRITE_FAILED") {
			t.Fatal("only a blocking report preserves its data when metadata cannot be written")
		}
	}
}
