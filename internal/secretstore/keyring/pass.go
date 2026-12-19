package keyring

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

type passRing struct {
	keyring.Keyring
	root, prefix string
}

// Pass comes last in discovery. Check its initialization only after the
// native backends decline. Never treat a refused wallet as a fallback signal.
func openProduction(cfg keyring.Config, name string) (keyring.Keyring, error) {
	if !slices.Contains(cfg.AllowedBackends, keyring.PassBackend) {
		return openPlatform(cfg)
	}
	native := cfg
	native.AllowedBackends = slices.DeleteFunc(slices.Clone(cfg.AllowedBackends), func(b keyring.BackendType) bool {
		return b == keyring.PassBackend
	})
	if len(native.AllowedBackends) != 0 {
		ring, err := openPlatform(native)
		if !errors.Is(err, keyring.ErrNoAvailImpl) {
			return ring, err
		}
	}
	cfg.AllowedBackends = []keyring.BackendType{keyring.PassBackend}
	root := cfg.PassDir
	if root == "" {
		root = os.Getenv("PASSWORD_STORE_DIR")
	}
	if root == "" {
		root = "~/.password-store"
	}
	dir, err := keyring.ExpandTilde(root)
	if err != nil {
		return nil, secretstore.ErrPassUnavailable
	}
	cfg.PassDir = dir
	ring, err := keyring.Open(cfg)
	if err != nil {
		return nil, err
	}
	if !passInitialized(dir, cfg.PassPrefix, name) {
		return nil, secretstore.ErrPassUnavailable
	}
	return &passRing{Keyring: ring, root: filepath.Clean(dir), prefix: cfg.PassPrefix}, nil
}

// Keys preserves the directory entry spelling. A lookup can resolve another
// spelling of that entry on this filesystem without decrypting the value.
func (r *passRing) existingAlias(name string) (bool, error) {
	info, err := os.Stat(filepath.Join(r.root, r.prefix, name+".gpg"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, secretstore.ErrPassUnavailable
	}
	return true, nil
}

// Check recipient metadata without running pass or reading key material.
// pass init -p may configure recipients for only part of the store.
func passInitialized(root, prefix, name string) bool {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	if os.Getenv("PASSWORD_STORE_KEY") != "" {
		return true
	}

	root = filepath.Clean(root)
	dir := filepath.Join(root, prefix, filepath.Dir(name))
	for {
		info, err := os.Stat(filepath.Join(dir, ".gpg-id"))
		if err == nil {
			return info.Mode().IsRegular() && info.Size() > 0
		}
		if !os.IsNotExist(err) || dir == root {
			break
		}
		dir = filepath.Dir(dir)
	}
	if name != "" {
		return false
	}
	// A listing may precede exporting a named service. Recognize nested
	// initialization even if the default service has no entries.
	found := false
	_ = filepath.WalkDir(filepath.Join(root, "env-vault"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == ".gpg-id" {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				found = true
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}
