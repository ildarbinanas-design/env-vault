//go:build darwin && cgo

package keyring

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#cgo CFLAGS: -Wno-deprecated-declarations
#include <Security/Security.h>
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"math"
	"unsafe"

	"github.com/99designs/keyring"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

func openPlatform(cfg keyring.Config) (keyring.Keyring, error) {
	for _, backend := range cfg.AllowedBackends {
		one := cfg
		one.AllowedBackends = []keyring.BackendType{backend}
		ring, err := keyring.Open(one)
		if err != nil {
			continue
		}
		if backend == keyring.KeychainBackend {
			return &macKeychain{Keyring: ring, service: cfg.ServiceName, find: findMacItem}, nil
		}
		return ring, nil
	}
	return nil, keyring.ErrNoAvailImpl
}

// The existing generic passwords live in file-based keychains. The legacy
// SecKeychain API exposes the owning keychain and its lock status. Neither
// the default keychain nor the first keychain in the search list has to own
// the matching item.
type nativeMacItem struct{ ref C.SecKeychainItemRef }

func findMacItem(service, name string) (macItem, error) {
	if len(service) > math.MaxUint32 || len(name) > math.MaxUint32 {
		return nil, errors.New("keychain identifier too long")
	}
	s, n := C.CString(service), C.CString(name)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(n))
	var ref C.SecKeychainItemRef
	// Both password length and password data must be NULL for metadata only.
	status := C.SecKeychainFindGenericPassword(0, C.UInt32(len(service)), s, C.UInt32(len(name)), n, nil, nil, &ref)
	if status == C.errSecItemNotFound {
		return nil, keyring.ErrKeyNotFound
	}
	if status != C.errSecSuccess || ref == 0 {
		return nil, errors.New("cannot locate keychain item")
	}
	return nativeMacItem{ref}, nil
}

func (item nativeMacItem) release() {
	C.CFRelease(C.CFTypeRef(item.ref))
}

func (item nativeMacItem) unlocked() (bool, error) {
	var owner C.SecKeychainRef
	if C.SecKeychainItemCopyKeychain(item.ref, &owner) != C.errSecSuccess || owner == 0 {
		return false, errors.New("cannot identify the item's keychain")
	}
	defer C.CFRelease(C.CFTypeRef(owner))
	var status C.SecKeychainStatus
	if C.SecKeychainGetStatus(owner, &status) != C.errSecSuccess {
		return false, errors.New("cannot check keychain lock status")
	}
	return status&C.kSecUnlockStateStatus != 0, nil
}

func (item nativeMacItem) data() ([]byte, error) {
	var size C.UInt32
	var data unsafe.Pointer
	status := C.SecKeychainItemCopyAttributesAndData(item.ref, nil, nil, nil, &size, &data)
	if status == C.errSecItemNotFound {
		return nil, keyring.ErrKeyNotFound
	}
	if status != C.errSecSuccess {
		return nil, secretstore.ErrUnreadable
	}
	defer C.SecKeychainItemFreeAttributesAndData(nil, data)
	if size > math.MaxInt32 || size > 0 && data == nil {
		return nil, secretstore.ErrUnreadable
	}
	return C.GoBytes(data, C.int(size)), nil
}
