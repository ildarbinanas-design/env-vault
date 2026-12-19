package teststore

import (
	"context"
	"crypto/rand"
	"encoding/gob"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

const (
	BackendEnv = "ENV_VAULT_BACKEND"
	AllowEnv   = "ENV_VAULT_ALLOW_INSECURE_TEST_BACKEND"
	StoreEnv   = "ENV_VAULT_TEST_STORE"
)

type Store struct {
	rootDir, path string
	mu            sync.Mutex
}

type diskData struct {
	Services map[string]map[string][]byte
}

func EnabledFromEnv() bool {
	if !RequestedFromEnv() {
		return false
	}
	_, err := NewFromEnv("test")
	return err == nil
}

func RequestedFromEnv() bool {
	return os.Getenv(BackendEnv) == "test" || os.Getenv(AllowEnv) != "" || os.Getenv(StoreEnv) != ""
}

func NewFromEnv(command string) (*Store, error) {
	if os.Getenv(BackendEnv) != "test" {
		return nil, apperrors.BackendUnavailable(command, "Test backend was not requested", "Unset test backend env vars or set all required test backend gates", secretstore.ErrUnavailable)
	}
	if os.Getenv(AllowEnv) != "1" {
		return nil, apperrors.BackendUnavailable(command, "Insecure test backend is not explicitly allowed", "Set ENV_VAULT_ALLOW_INSECURE_TEST_BACKEND=1 only in tests", secretstore.ErrUnavailable)
	}
	path := os.Getenv(StoreEnv)
	if path == "" {
		return nil, apperrors.BackendUnavailable(command, "Test backend store path is missing", "Set ENV_VAULT_TEST_STORE to an absolute path under /tmp", secretstore.ErrUnavailable)
	}
	store, err := tempStore(path)
	if err != nil {
		return nil, apperrors.BackendUnavailable(command, "Test backend store path must be under /tmp", "Use ENV_VAULT_TEST_STORE=/tmp/env-vault-test-store", secretstore.ErrUnavailable)
	}
	return store, nil
}

func (s *Store) Set(_ context.Context, service, name string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.read()
	if err != nil {
		return err
	}
	if data.Services[service] == nil {
		data.Services[service] = map[string][]byte{}
	}
	data.Services[service][name] = append([]byte(nil), value...)
	return s.write(data)
}

func (s *Store) Get(_ context.Context, service, name string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.read()
	if err != nil {
		return nil, err
	}
	value, ok := data.Services[service][name]
	if !ok {
		return nil, secretstore.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (s *Store) Exists(ctx context.Context, service, name string) (bool, error) {
	_, err := s.Get(ctx, service, name)
	if err == secretstore.ErrNotFound {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) Delete(_ context.Context, service, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.read()
	if err != nil {
		return err
	}
	if _, ok := data.Services[service][name]; !ok {
		return secretstore.ErrNotFound
	}
	delete(data.Services[service], name)
	return s.write(data)
}

func (s *Store) List(_ context.Context, service string) ([]secretstore.Metadata, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.read()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(data.Services[service]))
	for name := range data.Services[service] {
		names = append(names, name)
	}
	sort.Strings(names)
	items := make([]secretstore.Metadata, 0, len(names))
	for _, name := range names {
		items = append(items, secretstore.Metadata{
			Service:  service,
			Name:     name,
			RecordID: secretstore.RecordID(service, name),
		})
	}
	return items, nil
}

func (s *Store) read() (diskData, error) {
	data := diskData{Services: map[string]map[string][]byte{}}
	root, err := s.openRoot()
	if err != nil {
		return data, err
	}
	defer root.Close()
	file, err := root.Open(s.path)
	if os.IsNotExist(err) {
		return data, nil
	}
	if err != nil {
		return data, err
	}
	defer file.Close()
	if err := gob.NewDecoder(file).Decode(&data); err != nil {
		return data, err
	}
	if data.Services == nil {
		data.Services = map[string]map[string][]byte{}
	}
	return data, nil
}

func (s *Store) write(data diskData) error {
	root, err := s.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	parent := filepath.Dir(s.path)
	if err := root.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	// Publish a fresh inode so a hard link cannot cause an in-place
	// truncation or permission change to a file outside the temporary tree.
	tmp := filepath.Join(parent, ".env-vault-"+rand.Text())
	file, err := root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(file).Encode(data); err != nil {
		_ = file.Close()
		_ = root.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	if err := root.Rename(tmp, s.path); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}

// Validate even when no file operation follows, e.g. before choosing
// whether a transfer passphrase may come from test stdin.
func tempStore(path string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, os.ErrInvalid
	}
	dirs := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/tmp")
	}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, "/private/tmp")
	}
	for _, dir := range dirs {
		dir = filepath.Clean(dir)
		if !filepath.IsAbs(dir) || dir == filepath.Dir(dir) {
			continue
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			continue
		}
		// The trusted system directory itself may be an alias (/tmp on macOS).
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil || resolved == filepath.Dir(resolved) {
			return nil, os.ErrInvalid
		}
		s := &Store{rootDir: resolved, path: rel}
		root, err := s.openRoot()
		if err != nil {
			return nil, err
		}
		return s, root.Close()
	}
	return nil, os.ErrInvalid
}

// Keep all reads, directory creation and replacement relative to the same
// open root. Refuse existing links, including dangling ones. A missing
// suffix is valid during preflight and must not create anything.
func (s *Store) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return nil, err
	}
	var prefix string
	for part := range strings.SplitSeq(s.path, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			root.Close()
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (prefix != s.path && !info.IsDir()) || (prefix == s.path && !info.Mode().IsRegular()) {
			root.Close()
			return nil, os.ErrInvalid
		}
	}
	return root, nil
}
