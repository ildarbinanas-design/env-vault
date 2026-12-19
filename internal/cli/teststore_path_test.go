package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLinkedTestStoreCannotAuthorizePassphraseInput(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skip("symlinks unavailable")
	}
	setBackendGate(t, backendGateCase{backend: "test", allow: "1", path: filepath.Join(link, "store")})
	path := filepath.Join(dir, "invalid.evb")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"import", path}, {"import", "--verify-only", path}, {"secret", "set", "check", "--dry-run"}} {
		input := &unreadInput{}
		code := newApp(input, io.Discard, io.Discard).run(args)
		if code != 4 || input.reads != 0 {
			t.Fatalf("exit %d, input reads %d", code, input.reads)
		}
	}
}
