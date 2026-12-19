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
	if err := store.ValidateIdentities([]secretstore.Metadata{{Service: "Équipe", Name: "token"}, {Service: "E\u0301quipe", Name: "token"}}); err != nil {
		t.Fatal("pass normalization reached a native keychain")
	}
}

func TestPassCanonicalSpellingIndependentOfCase(t *testing.T) {
	seen := passIdentityIndex{canonical: make(map[string]int), folded: make(map[string]int)}
	for i, service := range []string{"équipe", "ÉQUIPE", "Équipe", "ÉquiPe", "E\u0301quipe"} {
		previous, sameSpelling := seen.candidate(i, secretstore.Metadata{Service: service, Name: "probe"})
		if i == 4 {
			if previous != 2 || !sameSpelling {
				t.Fatal("earlier case variants hid a later canonical collision")
			}
		} else if sameSpelling {
			t.Fatal("canonical comparison folded case")
		}
	}
	if previous, _ := seen.candidate(5, secretstore.Metadata{Service: "Équipe", Name: "other"}); previous != -1 {
		t.Fatal("different secret names collided")
	}
	if _, same := seen.candidate(6, secretstore.Metadata{Service: "Équipe", Name: "Probe"}); same {
		t.Fatal("canonical comparison folded the secret name")
	}
	// A normalization-sensitive filesystem keeps the two services separate.
	distinct := passIdentityIndex{folded: make(map[string]int)}
	for i, service := range []string{"Équipe", "E\u0301quipe"} {
		if prev, _ := distinct.candidate(i, secretstore.Metadata{Service: service, Name: "probe"}); prev != -1 {
			t.Fatal("distinct services became aliases")
		}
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
