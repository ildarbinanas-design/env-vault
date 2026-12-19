//go:build !windows && !darwin

package keyring

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// For two new files, compare alternate spellings of known metadata on the
// destination volume. Never create a probe file during import preflight.
func (r *passRing) ignoresCase(dir string) (bool, error) {
	for {
		for _, name := range []string{".gpg-id", "env-vault"} {
			info, err := os.Stat(filepath.Join(dir, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return false, err
			}
			alias, err := os.Stat(filepath.Join(dir, strings.ToUpper(name)))
			if os.IsNotExist(err) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			return os.SameFile(info, alias), nil
		}
		if dir == r.root {
			return false, secretstore.ErrPassUnavailable
		}
		dir = filepath.Dir(dir)
	}
}
