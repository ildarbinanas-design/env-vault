package keyring

import (
	"context"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// Keep the same item reference across both calls. A second search by name
// could read a different item if the keychain search list changed.
type macItem interface {
	unlocked() (bool, error)
	data() ([]byte, error)
	release()
}

type macKeychain struct {
	keyring.Keyring
	service string
	find    func(service, name string) (macItem, error)
}

func (k *macKeychain) Get(name string) (keyring.Item, error) {
	return k.getContext(context.Background(), name)
}

func (k *macKeychain) getContext(ctx context.Context, name string) (keyring.Item, error) {
	item, err := k.find(k.service, name)
	if err != nil {
		return keyring.Item{}, err
	}
	defer item.release()
	if ctx.Err() != nil {
		return keyring.Item{}, secretstore.ErrTimeout
	}
	unlocked, err := item.unlocked()
	if err != nil {
		return keyring.Item{}, err
	}
	if !unlocked {
		return keyring.Item{}, secretstore.ErrKeychainLocked
	}
	// The OS can still relock the keychain or require an ACL prompt. Avoid
	// initiating either request if the metadata lookup outlasted the caller.
	if ctx.Err() != nil {
		return keyring.Item{}, secretstore.ErrTimeout
	}
	data, err := item.data()
	if err != nil {
		return keyring.Item{}, err
	}
	return keyring.Item{Key: name, Data: data}, nil
}
