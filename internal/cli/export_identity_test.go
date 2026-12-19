package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

type exportAliasStore struct {
	secretstore.Store
	match       func(string, string) (bool, error)
	lists, gets []string
}

func (s *exportAliasStore) MatchService(a, b string) (bool, error) {
	return s.match(a, b)
}

func (s *exportAliasStore) List(ctx context.Context, service string) ([]secretstore.Metadata, error) {
	s.lists = append(s.lists, service)
	return s.Store.List(ctx, strings.ToLower(service))
}

func (s *exportAliasStore) Get(ctx context.Context, service, name string) ([]byte, error) {
	s.gets = append(s.gets, service)
	return s.Store.Get(ctx, strings.ToLower(service), name)
}

func TestExportServiceIdentity(t *testing.T) {
	checkExportServiceIdentity(t, func(a, b string) (bool, error) { return strings.EqualFold(a, b), nil })
}

func checkExportServiceIdentity(t *testing.T, match func(string, string) (bool, error)) {
	t.Helper()
	newTransferEnv(t)
	for _, service := range []string{"env-vault", "team", "team:ci"} {
		setSecret(t, "probe", testutil.EphemeralValue(t), "--service", service)
	}
	for _, dry := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "export.evb")
		var out, diag bytes.Buffer
		app := newApp(strings.NewReader(""), &out, &diag)
		store := &exportAliasStore{match: match}
		app.wrapStore = func(base secretstore.Store) secretstore.Store { store.Store = base; return store }
		app.passphraseReader = func(string) ([]byte, error) {
			if dry {
				t.Fatal("dry run prompted for a passphrase")
			}
			return []byte(transferPassphrase), nil
		}
		args := []string{"--json", "export", "--out", path, "--with-service", "ENV-VAULT", "--with-service", "Team", "--with-services", "TEAM,team:ci", "--with-service", "TEAM:CI"}
		if dry {
			args = append(args, "--dry-run")
		}
		if app.run(args) != 0 {
			t.Fatal("export failed")
		}
		want := []string{"env-vault", "Team", "team:ci"}
		if !slices.Equal(store.lists, want) || dry && len(store.gets) > 0 || !dry && !slices.Equal(store.gets, want) {
			t.Fatal("duplicate service access or first spelling lost")
		}
		data := decodeEnvelope(t, out.String()).Data
		if data["secret_count"] != float64(len(want)) || !slices.Equal(data["services"].([]any), []any{"env-vault", "Team", "team:ci"}) {
			t.Fatal("reported service identities differ from selection")
		}
		if !dry {
			verified := mustRunCLI(t, "", transferPassphrase, "--json", "import", "--verify-only", path)
			if decodeEnvelope(t, verified).Data["secret_count"] != float64(len(want)) {
				t.Fatal("duplicate container records")
			}
		}
	}
}

func TestExportServiceComparisonFailureStopsBeforeListing(t *testing.T) {
	newTransferEnv(t)
	var out, diag bytes.Buffer
	app := newApp(strings.NewReader(""), &out, &diag)
	store := &exportAliasStore{match: func(string, string) (bool, error) { return false, secretstore.ErrUnavailable }}
	app.wrapStore = func(base secretstore.Store) secretstore.Store { store.Store = base; return store }
	if code := app.run([]string{"--json", "export", "--dry-run", "--out", "unused.evb", "--with-service", "Team"}); code != 4 || len(store.lists) != 0 {
		t.Fatal("comparison failure did not stop before listing")
	}
	assertErrorCode(t, out.String(), "BACKEND_UNAVAILABLE")
}
