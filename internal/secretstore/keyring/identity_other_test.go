//go:build !windows

package keyring

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/99designs/keyring"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

func TestOtherPlatformsRetainCaseSensitiveIdentity(t *testing.T) {
	// Exercise a native-style ring without opening the test runner's keychain.
	store := storeWith(&memoryKeyring{})
	if err := store.ValidateIdentities([]secretstore.Metadata{{Service: "Team", Name: "TOKEN"}, {Service: "team", Name: "token"}}); err != nil {
		t.Fatal("Windows identity rules reached another platform")
	}
}

func TestAutomaticPassCollisionCheck(t *testing.T) {
	root := t.TempDir()
	markPassDirectory(t, root)
	pass := filepath.Join(root, "pass")
	if err := os.WriteFile(pass, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	store := Store{allowedBackends: []keyring.BackendType{keyring.InvalidBackend, keyring.PassBackend}, passCmd: pass, passDir: root}
	_, err := os.Stat(filepath.Join(root, ".GPG-ID"))
	fold := err == nil
	if !fold && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, records := range [][]secretstore.Metadata{
		{{Service: "Team", Name: "token"}, {Service: "team", Name: "token"}},
		{{Service: "team", Name: "Token"}, {Service: "team", Name: "token"}},
		{{Service: "team", Name: "dir/Token"}, {Service: "team", Name: "Dir/token"}},
	} {
		err := store.ValidateIdentities(records)
		if fold && !errors.Is(err, secretstore.ErrIdentityCollision) || !fold && err != nil {
			t.Fatal("automatic pass selection ignored file identity")
		}
	}
}
