package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/config"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func TestExecPreflightOrder(t *testing.T) {
	setupExecMetadata(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	missing := filepath.Join(dir, "absent.exe")
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := config.Empty()
	cfg.Profiles["dev"] = config.Profile{Secrets: []config.SecretMapping{
		{Name: "absent", Env: "TOKEN", Required: true},
	}}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry-run=%t", dryRun), func(t *testing.T) {
			check := func(wantExit int, wantCode string, args ...string) {
				t.Helper()
				var stdout, stderr bytes.Buffer
				app := newApp(nil, &stdout, &stderr)
				app.currentEnv = []string{"COLLISION="}
				app.wrapStore = func(secretstore.Store) secretstore.Store {
					t.Fatal("exec opened a store during preflight")
					return nil
				}
				flags := []string{"--json", "--config", cfgPath}
				if dryRun {
					flags = append(flags, "--dry-run")
				}
				exit := app.run(append(append(flags, "exec"), args...))
				assertExecMetadataError(t, exit, stdout.Bytes(), wantExit, wantCode)
			}
			check(2, "USAGE", "unknown", "--", "")
			check(2, "PROFILE_NOT_FOUND", "unknown", "--", missing)
			check(2, "USAGE", "--secret", "bad-mapping", "--", missing)
			check(5, "CONFIG_INVALID", "dev", "--secret", "other:token", "--", missing)
			check(127, "COMMAND_NOT_FOUND", "dev", "--", missing)
			check(127, "COMMAND_NOT_FOUND", "--secret", "absent:collision", "--", "absent.exe")
			check(126, "COMMAND_NOT_EXECUTABLE", "dev", "--", dir)
			if runtime.GOOS != "windows" {
				path := filepath.Join(dir, "not-executable")
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				check(126, "COMMAND_NOT_EXECUTABLE", "dev", "--", path)
			}

			// A rejected backend never reaches wrapStore. Check selection separately.
			setBackendGate(t, backendGateCase{backend: "unsupported"})
			check(5, "CONFIG_INVALID", "dev", "--secret", "other:token", "--", missing)
			check(127, "COMMAND_NOT_FOUND", "dev", "--", missing)
			check(126, "COMMAND_NOT_EXECUTABLE", "dev", "--", dir)
			check(4, "BACKEND_UNAVAILABLE", "dev", "--", os.Args[0], "-test.run=^$")
		})
	}
}

type removeCommandStore struct {
	secretstore.Store
	path string
}

func (s removeCommandStore) Get(ctx context.Context, service, name string) ([]byte, error) {
	value, err := s.Store.Get(ctx, service, name)
	if err != nil {
		return nil, err
	}
	return value, os.Remove(s.path)
}

func TestExecRechecksCommandAfterGet(t *testing.T) {
	setupExecMetadata(t)
	path := filepath.Join(t.TempDir(), "disappearing.exe")
	if err := os.WriteFile(path, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := newApp(nil, &stdout, &stderr)
	app.currentEnv = nil
	value := testutil.EphemeralValue(t)
	app.wrapStore = func(store secretstore.Store) secretstore.Store {
		if err := store.Set(t.Context(), secretstore.DefaultService, "token", []byte(value)); err != nil {
			t.Fatal("cannot seed test store")
		}
		return removeCommandStore{store, path}
	}
	exit := app.run([]string{"--json", "exec", "--secret", "token:TOKEN", "--", path})
	testutil.AssertNotContains(t, "exec output", stdout.String()+stderr.String(), value)
	assertExecMetadataError(t, exit, stdout.Bytes(), 127, "COMMAND_NOT_FOUND")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("successful Get did not remove the executable")
	}
}
