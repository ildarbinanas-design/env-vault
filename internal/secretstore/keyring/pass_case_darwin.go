package keyring

import (
	"golang.org/x/sys/unix"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// Darwin's _PC_CASE_SENSITIVE (sys/unistd.h) reports the actual volume
// setting, including for empty password stores. No test file is needed.
func (r *passRing) ignoresCase(dir string) (bool, error) {
	const pcCaseSensitive = 11
	mode, err := unix.Pathconf(dir, pcCaseSensitive)
	if err != nil {
		return false, err
	}
	if mode != 0 && mode != 1 {
		return false, secretstore.ErrPassUnavailable
	}
	return mode == 0, nil
}
