package runner

import (
	"os"
	"syscall"
)

// Windows LookPath uses PATHEXT rather than Unix execute permissions.
func pathHasNonExecutable(string) bool { return false }

// Keep explicit Windows paths literal, without adding PATHEXT suffixes.
func checkExplicitPath(name string) error {
	info, err := os.Stat(name)
	if err == nil && info.IsDir() {
		return syscall.EISDIR
	}
	return err
}
