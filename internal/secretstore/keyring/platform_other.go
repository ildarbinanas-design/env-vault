//go:build !linux && !windows && (!darwin || !cgo)

package keyring

import "github.com/99designs/keyring"

func openPlatform(cfg keyring.Config) (keyring.Keyring, error) { return keyring.Open(cfg) }
