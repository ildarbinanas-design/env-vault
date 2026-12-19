package teststore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func selectStore(t *testing.T, path string) {
	t.Helper()
	t.Setenv(BackendEnv, "test")
	t.Setenv(AllowEnv, "1")
	t.Setenv(StoreEnv, path)
}

func TestStoreRejectsLinksAndUnsafeObjects(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{os.TempDir(), dir, filepath.Join(regular, "child")} {
		selectStore(t, path)
		if _, err := NewFromEnv("test"); err == nil {
			t.Fatal("unsafe store accepted")
		}
	}
	for _, tc := range []struct {
		name, dest string
		child      bool
	}{
		{"directory", dir, true}, {"file", regular, false}, {"dangling", filepath.Join(dir, "missing"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := filepath.Join(dir, tc.name)
			if err := os.Symlink(tc.dest, link); err != nil {
				t.Skip("symlinks unavailable")
			}
			if tc.child {
				link = filepath.Join(link, "nested", "data")
			}
			selectStore(t, link)
			if _, err := NewFromEnv("test"); err == nil {
				t.Fatal("accepted a link in test store path")
			}
		})
	}
}

func TestStoreRechecksPathBeforeIO(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "parent")
	selectStore(t, filepath.Join(parent, "store"))
	store, err := NewFromEnv("test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatal("validation created a directory")
	}
	if err := os.Symlink(dir, parent); err != nil {
		t.Skip("symlinks unavailable")
	}
	ctx := context.Background()
	if _, err := store.List(ctx, "test"); err == nil {
		t.Fatal("followed a replacement directory link on read")
	}
	value := []byte(testutil.EphemeralValue(t))
	defer clear(value)
	if err := store.Set(ctx, "test", "item", value); err == nil {
		t.Fatal("followed a replacement directory link on write")
	}
	if _, err := os.Stat(filepath.Join(dir, "store")); !os.IsNotExist(err) {
		t.Fatal("wrote through a link")
	}
}

func TestStoreReplacementDoesNotTruncateSharedInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "store")
	selectStore(t, path)
	store, err := NewFromEnv("test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	value := []byte(testutil.EphemeralValue(t))
	defer clear(value)
	if err := store.Set(ctx, "test", "item", value); err != nil {
		t.Fatal("cannot create disposable store")
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Link(path, alias); err != nil {
		t.Skip("hard links unavailable")
	}
	if err := store.Delete(ctx, "test", "item"); err != nil {
		t.Fatal("cannot replace disposable store")
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(alias)
	if err != nil || os.SameFile(first, second) {
		t.Fatal("another directory entry was modified")
	}
}
