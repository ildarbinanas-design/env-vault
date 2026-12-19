package keyring

import (
	"context"
	stderrors "errors"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"time"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// backendTimeout bounds every backend call. A system prompt that nobody
// answers, such as a macOS Keychain prompt shown to a LaunchAgent after an
// upgrade or a locked Secret Service collection, would otherwise block the
// command forever.
var backendTimeout = 2 * time.Minute

// winCredMaxValueBytes is CRED_MAX_CREDENTIAL_BLOB_SIZE, the largest value
// Windows Credential Manager stores.
const winCredMaxValueBytes = 2560

type Store struct {
	allowedBackends []keyring.BackendType
	unavailableErr  error
	passCmd         string
	passDir         string
	openKeyring     func(keyring.Config) (keyring.Keyring, error)
	notFoundCheck   *bool
	winCredCheck    *bool
}

// withTimeout runs call and gives up after backendTimeout. The abandoned call
// keeps running in the background, and a backend helper such as pass or gpg
// may still finish its work after the command has reported the timeout.
func withTimeout[T any](call func() (T, error)) (T, error) {
	return withContextTimeout(context.Background(), call)
}

func withContextTimeout[T any](ctx context.Context, call func() (T, error)) (T, error) {
	return withCallDeadline(ctx, func(context.Context) (T, error) { return call() })
}

// Multi-step adapters need the same deadline as their caller so that a late
// metadata result cannot start another operation after the caller gives up.
func withCallDeadline[T any](ctx context.Context, call func(context.Context) (T, error)) (T, error) {
	if ctx.Err() != nil {
		var zero T
		return zero, secretstore.ErrTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, backendTimeout)
	defer cancel()
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := call(ctx)
		done <- result{value, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		var zero T
		return zero, secretstore.ErrTimeout
	}
}

func New() Store {
	return Store{
		allowedBackends: productionAllowedBackends(),
		unavailableErr:  secretstore.ErrUnavailable,
	}
}

func NewPass() Store {
	return Store{
		allowedBackends: []keyring.BackendType{keyring.PassBackend},
		unavailableErr:  secretstore.ErrPassUnavailable,
	}
}

func (s Store) Set(ctx context.Context, service, name string, value []byte) error {
	if err := secretstore.ValidateSecretName(name); err != nil {
		return fmt.Errorf("invalid secret name: %w", err)
	}
	// Windows Credential Manager refuses a larger value, and the refusal would
	// otherwise read as an unavailable backend.
	if limit := s.MaxValueBytes(); limit > 0 && len(value) > limit {
		return fmt.Errorf("%w: Windows Credential Manager stores at most %d bytes", secretstore.ErrValueTooLarge, limit)
	}
	kr, err := s.openContext(ctx, service, name)
	if err != nil {
		return err
	}
	_, err = withContextTimeout(ctx, func() (struct{}, error) {
		return struct{}{}, kr.Set(keyring.Item{
			Key:         name,
			Data:        append([]byte(nil), value...),
			Label:       name,
			Description: "env-vault secret",
		})
	})
	if err != nil {
		return s.backendError(err)
	}
	return nil
}

func (s Store) Get(ctx context.Context, service, name string) ([]byte, error) {
	if err := secretstore.ValidateSecretName(name); err != nil {
		return nil, fmt.Errorf("invalid secret name: %w", err)
	}
	kr, err := s.openContext(ctx, service, name)
	if err != nil {
		return nil, err
	}
	item, err := withCallDeadline(ctx, func(ctx context.Context) (keyring.Item, error) {
		if reader, ok := kr.(interface {
			getContext(context.Context, string) (keyring.Item, error)
		}); ok {
			return reader.getContext(ctx, name)
		}
		return kr.Get(name)
	})
	if stderrors.Is(err, keyring.ErrKeyNotFound) {
		if !s.notFoundMayHideRefusal() {
			return nil, secretstore.ErrNotFound
		}
		// The macOS Keychain backend reports a denied prompt or a locked
		// keychain as "not found". A record that is still listed was refused,
		// not missing, and must not be treated as an absent optional secret.
		keys, keysErr := withContextTimeout(ctx, kr.Keys)
		if keysErr != nil {
			return nil, s.backendError(keysErr)
		}
		if slices.Contains(keys, name) {
			return nil, s.backendError(secretstore.ErrUnreadable)
		}
		return nil, secretstore.ErrNotFound
	}
	if err != nil {
		return nil, s.backendError(err)
	}
	return append([]byte(nil), item.Data...), nil
}

// Exists answers from the backend's key listing, the same metadata that List
// reads. Get would decrypt the value only to discard it, and on macOS it asks
// for Keychain access to the item just to report that the record exists.
func (s Store) Exists(ctx context.Context, service, name string) (bool, error) {
	if err := secretstore.ValidateSecretName(name); err != nil {
		return false, fmt.Errorf("invalid secret name: %w", err)
	}
	kr, err := s.openContext(ctx, service, name)
	if err != nil {
		return false, err
	}
	keys, err := withContextTimeout(ctx, kr.Keys)
	if err != nil {
		return false, s.backendError(err)
	}
	if matcher, ok := kr.(interface {
		MatchName(string, string) (bool, error)
	}); ok {
		for _, key := range keys {
			match, err := matcher.MatchName(key, name)
			if err != nil {
				return false, s.backendError(err)
			}
			if match {
				return true, nil
			}
		}
		return false, nil
	}
	if slices.Contains(keys, name) {
		return true, nil
	}
	if pass, ok := kr.(*passRing); ok {
		exists, err := withContextTimeout(ctx, func() (bool, error) { return pass.existingAlias(name) })
		return exists, s.backendError(err)
	}
	return false, nil
}

func (s Store) Delete(ctx context.Context, service, name string) error {
	if err := secretstore.ValidateSecretName(name); err != nil {
		return fmt.Errorf("invalid secret name: %w", err)
	}
	kr, err := s.openContext(ctx, service, name)
	if err != nil {
		return err
	}
	_, err = withContextTimeout(ctx, func() (struct{}, error) { return struct{}{}, kr.Remove(name) })
	if stderrors.Is(err, keyring.ErrKeyNotFound) {
		return secretstore.ErrNotFound
	} else if err != nil {
		return s.backendError(err)
	}
	return nil
}

func (s Store) List(ctx context.Context, service string) ([]secretstore.Metadata, error) {
	kr, err := s.openContext(ctx, service, "")
	if err != nil {
		return nil, err
	}
	keys, err := withContextTimeout(ctx, kr.Keys)
	if err != nil {
		return nil, s.backendError(err)
	}
	sort.Strings(keys)
	items := make([]secretstore.Metadata, 0, len(keys))
	for _, name := range keys {
		items = append(items, secretstore.Metadata{
			Service:  service,
			Name:     name,
			RecordID: secretstore.RecordID(service, name),
		})
	}
	return items, nil
}

func productionAllowedBackends() []keyring.BackendType {
	return []keyring.BackendType{
		keyring.KeychainBackend,
		keyring.SecretServiceBackend,
		keyring.KWalletBackend,
		keyring.WinCredBackend,
		keyring.PassBackend,
	}
}

// notFoundMayHideRefusal reports whether a "not found" from Get needs a
// second look. Only the macOS Keychain backend folds a refused or locked read
// into "not found"; on Linux an extra listing could open a Secret Service
// unlock prompt for a secret that is simply absent.
func (s Store) notFoundMayHideRefusal() bool {
	if s.notFoundCheck != nil {
		return *s.notFoundCheck
	}
	return runtime.GOOS == "darwin" && !slices.Equal(s.allowedBackends, []keyring.BackendType{keyring.PassBackend})
}

// MaxValueBytes returns the largest value the backend stores, or 0 when
// env-vault knows of no limit. It implements secretstore.ValueLimiter.
func (s Store) MaxValueBytes() int {
	if s.usesWinCred() {
		return winCredMaxValueBytes
	}
	return 0
}

// usesWinCred reports whether the store writes to Windows Credential Manager.
// On Windows it is the first production backend that opens, and only the
// explicit pass store leaves it out.
func (s Store) usesWinCred() bool {
	if s.winCredCheck != nil {
		return *s.winCredCheck
	}
	if runtime.GOOS != "windows" {
		return false
	}
	return len(s.allowedBackends) == 0 || slices.Contains(s.allowedBackends, keyring.WinCredBackend)
}

func (s Store) open(service string) (keyring.Keyring, error) {
	return s.openContext(context.Background(), service, "")
}

func (s Store) openContext(ctx context.Context, service, name string) (keyring.Keyring, error) {
	if err := secretstore.ValidateServiceName(service); err != nil {
		return nil, fmt.Errorf("invalid service name: %w", err)
	}
	allowed := append([]keyring.BackendType(nil), s.allowedBackends...)
	if len(allowed) == 0 {
		allowed = productionAllowedBackends()
	}
	openKeyring := s.openKeyring
	if openKeyring == nil {
		openKeyring = func(cfg keyring.Config) (keyring.Keyring, error) {
			return openProduction(cfg, name)
		}
	}
	// pass cannot keep a service name with a slash apart from secret names,
	// so such a service never falls back to it. If pass was the only
	// backend, stop here with the slash rule: keyring.Open would read a nil
	// list as every backend built in for the OS, down to the file backend
	// env-vault never allows, and an empty one as no backend at all.
	var withoutPass bool
	if secretstore.ValidatePassServiceName(service) != nil && slices.Contains(allowed, keyring.PassBackend) {
		allowed = slices.DeleteFunc(allowed, func(backend keyring.BackendType) bool { return backend == keyring.PassBackend })
		if len(allowed) == 0 {
			return nil, fmt.Errorf("invalid service name: %w", secretstore.ErrPassServiceSlash)
		}
		withoutPass = true
	}
	cfg := keyring.Config{
		ServiceName:            service,
		AllowedBackends:        allowed,
		KeychainSynchronizable: false,
		PassCmd:                s.passCmd,
		PassDir:                s.passDir,
		// The pass backend ignores ServiceName and keys entries by PassPrefix.
		// Without an explicit prefix it operates on the user's entire
		// ~/.password-store, so List/Delete would enumerate and destroy
		// unrelated personal entries. Scope every operation to env-vault's own
		// namespace, per service, to keep it isolated and consistent with the
		// other backends' ServiceName scoping.
		PassPrefix: "env-vault/" + service,
	}
	kr, err := withContextTimeout(ctx, func() (keyring.Keyring, error) { return openKeyring(cfg) })
	if withoutPass && stderrors.Is(err, keyring.ErrNoAvailImpl) {
		// Tell a missing backend apart from one that is only pass.
		passCfg := cfg
		passCfg.AllowedBackends = []keyring.BackendType{keyring.PassBackend}
		if _, passErr := withContextTimeout(ctx, func() (keyring.Keyring, error) { return openKeyring(passCfg) }); passErr == nil {
			return nil, s.backendError(secretstore.ErrPassServiceSlash)
		}
	}
	if err != nil {
		return nil, s.backendError(err)
	}
	return kr, err
}

func (s Store) backendError(err error) error {
	if err == nil {
		return nil
	}
	if s.unavailableErr == nil {
		s.unavailableErr = secretstore.ErrUnavailable
	}
	return fmt.Errorf("%w: %w", s.unavailableErr, err)
}
