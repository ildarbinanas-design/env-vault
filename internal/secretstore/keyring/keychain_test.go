package keyring

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/config"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/runner"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

type fakeMacItem struct {
	isUnlocked              bool
	statusErr, dataErr      error
	statusDelay, dataDelay  time.Duration
	value                   []byte
	checks, reads, releases int
}

func (i *fakeMacItem) unlocked() (bool, error) {
	i.checks++
	time.Sleep(i.statusDelay)
	return i.isUnlocked, i.statusErr
}

func (i *fakeMacItem) data() ([]byte, error) {
	i.reads++
	time.Sleep(i.dataDelay)
	return i.value, i.dataErr
}

func (i *fakeMacItem) release() { i.releases++ }

func fakeMacStore(item *fakeMacItem) Store {
	return storeWith(&macKeychain{
		Keyring: refusingKeyring{keys: []string{"token"}},
		service: secretstore.DefaultService,
		find: func(service, name string) (macItem, error) {
			if service != secretstore.DefaultService || name != "token" {
				return nil, keyring.ErrKeyNotFound
			}
			return item, nil
		},
	})
}

func TestMacKeychainLockedOptionalAndRecovery(t *testing.T) {
	ctx := context.Background()
	item := &fakeMacItem{value: []byte(testutil.EphemeralValue(t))}
	store := fakeMacStore(item)
	mappings := []config.SecretMapping{{Name: "token", Env: "TOKEN", Required: false}}
	if _, err := runner.Resolve(ctx, store, mappings, nil, runner.ResolveOptions{DryRun: true}); err != nil || item.checks != 0 || item.reads != 0 {
		t.Fatal("dry run must use only the key listing")
	}
	result, err := runner.Resolve(ctx, store, mappings, nil, runner.ResolveOptions{})
	var app *apperrors.AppError
	if !errors.As(err, &app) || app.Code != apperrors.CodeBackendUnavailable || app.ExitCode != 4 ||
		app.Remediation != secretstore.LockedKeychainRemediation || len(result.Env) != 0 {
		t.Fatal("locked optional mapping did not block exec with unlock guidance")
	}
	if item.checks != 1 || item.reads != 0 || item.releases != 1 {
		t.Fatal("locked item was retried, read or retained")
	}
	item.isUnlocked = true
	result, err = runner.Resolve(ctx, store, mappings, nil, runner.ResolveOptions{})
	if err != nil || len(result.Env) != 1 || result.Env[0] != "TOKEN="+string(item.value) ||
		item.checks != 2 || item.reads != 1 || item.releases != 2 {
		t.Fatal("independent retry did not recheck and resolve the unlocked item")
	}
}

func TestMacKeychainRefusalAndMissing(t *testing.T) {
	ctx := context.Background()
	statusErr := errors.New("owner status unavailable")
	for _, tt := range []struct {
		name      string
		item      fakeMacItem
		wantErr   error
		wantReads int
	}{
		{"status failed", fakeMacItem{isUnlocked: true, statusErr: statusErr}, statusErr, 0},
		{"access denied", fakeMacItem{isUnlocked: true, dataErr: secretstore.ErrUnreadable}, secretstore.ErrUnreadable, 1},
		{"listed but refused", fakeMacItem{isUnlocked: true, dataErr: keyring.ErrKeyNotFound}, secretstore.ErrUnreadable, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := fakeMacStore(&tt.item)
			got, err := store.Get(ctx, secretstore.DefaultService, "token")
			if !errors.Is(err, tt.wantErr) || !errors.Is(err, secretstore.ErrUnavailable) ||
				errors.Is(err, secretstore.ErrNotFound) || len(got) != 0 || tt.item.reads != tt.wantReads || tt.item.releases != 1 {
				t.Fatal("failed keychain operation did not fail closed")
			}
		})
	}
	item := &fakeMacItem{}
	if _, err := fakeMacStore(item).Get(ctx, secretstore.DefaultService, "absent"); !errors.Is(err, secretstore.ErrNotFound) || item.checks != 0 || item.reads != 0 {
		t.Fatal("unlisted item should be missing")
	}
}

func TestMacKeychainSharedDeadline(t *testing.T) {
	for _, tt := range []struct {
		name        string
		probe, read time.Duration
		wantReads   int
	}{
		{"probe outlives deadline", backendTimeout + time.Second, 0, 0},
		{"read has only the remaining time", backendTimeout - time.Second, 2 * time.Second, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				item := &fakeMacItem{isUnlocked: true, statusDelay: tt.probe, dataDelay: tt.read}
				start := time.Now()
				_, err := fakeMacStore(item).Get(context.Background(), secretstore.DefaultService, "token")
				if !errors.Is(err, secretstore.ErrTimeout) || time.Since(start) != backendTimeout {
					t.Fatal("probe and read did not share the backend deadline")
				}
				// Let the abandoned call finish and release the item.
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if item.reads != tt.wantReads || item.releases != 1 {
					t.Fatal("late result started a password request or retained an item")
				}
			})
		})
	}
}
