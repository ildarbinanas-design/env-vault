//go:build !windows

package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// LookPath discards permission errors while searching PATH. After that
// search fails, recover only the distinction between absent and unusable.
// This never chooses an executable or bypasses exec.ErrDot.
func pathHasNonExecutable(name string) bool {
	if name == "" {
		return false
	}
	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		candidate, err := filepath.Abs(filepath.Join(directory, name))
		if err != nil {
			continue
		}
		_, err = exec.LookPath(candidate)
		if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EISDIR) {
			return true
		}
	}
	return false
}

// For a path containing a slash LookPath checks effective execute access
// at that exact path. A mode bit for a different user is insufficient.
func checkExplicitPath(name string) error {
	_, err := exec.LookPath(name)
	return err
}
