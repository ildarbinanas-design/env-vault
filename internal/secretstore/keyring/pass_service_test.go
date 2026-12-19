package keyring

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func markPassDirectory(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PASSWORD_STORE_KEY", "")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gpg-id"), []byte("recipient-id"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPassRequiresInitializedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pass backend is unavailable on Windows")
	}
	ctx := context.Background()
	root := t.TempDir()
	t.Setenv("PASSWORD_STORE_DIR", filepath.Join(root, "store"))
	t.Setenv("PASSWORD_STORE_KEY", "")
	t.Setenv("PATH", root)
	if err := os.WriteFile(filepath.Join(root, "pass"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("PASSWORD_STORE_DIR")
	// No platform-native store is opened. Use an unavailable backend before
	// pass to exercise fallback through the production selector.
	fallback := Store{allowedBackends: []keyring.BackendType{keyring.InvalidBackend, keyring.PassBackend}}
	for _, store := range []Store{NewPass(), fallback} {
		if _, err := store.List(ctx, "team"); !errors.Is(err, secretstore.ErrPassUnavailable) {
			t.Fatal("absent pass directory looked like an empty store")
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store := NewPass()
	for _, marker := range []bool{false, true} {
		if marker {
			if err := os.WriteFile(filepath.Join(dir, ".gpg-id"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := store.Exists(ctx, "team", "token"); !errors.Is(err, secretstore.ErrPassUnavailable) {
			t.Fatal("missing or empty recipient metadata accepted")
		}
	}
	t.Setenv("PASSWORD_STORE_KEY", "recipient-id")
	if keys, err := store.List(ctx, "team"); err != nil || len(keys) != 0 {
		t.Fatal("explicit pass recipient did not allow an empty service")
	}
	markPassDirectory(t, dir)
	if keys, err := store.List(ctx, "team"); err != nil || len(keys) != 0 {
		t.Fatal("initialized root did not allow an empty service")
	}
}

func TestPassNestedRecipients(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pass backend is unavailable on Windows")
	}
	ctx := context.Background()
	store := NewPass()
	store.passDir = t.TempDir()
	store.passCmd = filepath.Join(store.passDir, "pass")
	if err := os.WriteFile(store.passCmd, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	markPassDirectory(t, filepath.Join(store.passDir, "env-vault", "team", "nested"))
	if keys, err := store.List(ctx, "team"); err != nil || len(keys) != 0 {
		t.Fatal("nested pass initialization was ignored")
	}
	if _, err := store.Exists(ctx, "team", "nested/new"); err != nil {
		t.Fatal("initialized subdirectory rejected")
	}
	if _, err := store.Exists(ctx, "team", "other/new"); !errors.Is(err, secretstore.ErrPassUnavailable) {
		t.Fatal("uninitialized sibling accepted")
	}
}

func TestPassStoreRefusesServiceWithSlash(t *testing.T) {
	store := Store{
		allowedBackends: []keyring.BackendType{keyring.PassBackend},
		openKeyring: func(cfg keyring.Config) (keyring.Keyring, error) {
			t.Errorf("a backend was opened with %v", cfg.AllowedBackends)
			return nil, keyring.ErrNoAvailImpl
		},
	}
	// "team/ci" + "tok" and "team" + "ci/tok" would both be env-vault/team/ci/tok.
	err := store.Set(context.Background(), "team/ci", "tok", []byte(testutil.EphemeralValue(t)))
	if !errors.Is(err, secretstore.ErrPassServiceSlash) {
		t.Fatalf("Set with service team/ci: err=%v, want ErrPassServiceSlash", err)
	}
}

func TestSlashedServiceNeverFallsBackToPass(t *testing.T) {
	ctx := context.Background()
	// production is the Linux order in which only pass is available.
	production := []keyring.BackendType{keyring.SecretServiceBackend, keyring.KWalletBackend, keyring.PassBackend}
	var calls [][]keyring.BackendType
	store := Store{
		allowedBackends: production,
		unavailableErr:  secretstore.ErrUnavailable,
		openKeyring: func(cfg keyring.Config) (keyring.Keyring, error) {
			calls = append(calls, slices.Clone(cfg.AllowedBackends))
			if slices.Contains(cfg.AllowedBackends, keyring.PassBackend) {
				return &memoryKeyring{items: map[string][]byte{}}, nil
			}
			return nil, keyring.ErrNoAvailImpl
		},
	}

	if _, err := store.Exists(ctx, "team", "ci/tok"); err != nil || len(calls) != 1 || !slices.Equal(calls[0], production) {
		t.Fatalf("service without a slash: err=%v calls=%v, want one open with pass allowed", err, calls)
	}

	calls = nil
	_, err := store.Exists(ctx, "team/ci", "tok")
	if !errors.Is(err, secretstore.ErrPassServiceSlash) {
		t.Fatalf("service with a slash when only pass is available: err=%v, want ErrPassServiceSlash", err)
	}
	if got := secretstore.BackendRemediation(err); got != secretstore.PassServiceRemediation {
		t.Fatalf("remediation=%q", got)
	}
	if len(calls) == 0 || slices.Contains(calls[0], keyring.PassBackend) {
		t.Fatalf("the first open for team/ci allowed pass: %v", calls)
	}

	// When no backend opens at all, the error stays an unavailable backend.
	store.openKeyring = func(keyring.Config) (keyring.Keyring, error) { return nil, keyring.ErrNoAvailImpl }
	_, err = store.Exists(ctx, "team/ci", "tok")
	if errors.Is(err, secretstore.ErrPassServiceSlash) || !errors.Is(err, secretstore.ErrUnavailable) {
		t.Fatalf("no backend at all: err=%v, want an unavailable backend", err)
	}
}
