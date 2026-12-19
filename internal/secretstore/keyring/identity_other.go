//go:build !windows

package keyring

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// Case variants need a filesystem check only when pass wins selection.
// Native keychains keep their own exact service and name semantics.
func (s Store) ValidateIdentities(records []secretstore.Metadata) error {
	seen := make(map[string]secretstore.Metadata, len(records))
	for _, current := range records {
		key := strings.Map(foldRune, current.Service+"\x00"+current.Name)
		previous, found := seen[key]
		if !found {
			seen[key] = current
			continue
		}
		if err := secretstore.ValidateSecretName(current.Name); err != nil {
			return err
		}
		kr, err := s.openContext(context.Background(), current.Service, current.Name)
		if err != nil {
			return err
		}
		pass, ok := kr.(*passRing)
		if !ok {
			continue
		}
		same, err := withTimeout(func() (bool, error) {
			return pass.sameDestination(previous, current)
		})
		if err != nil {
			return s.backendError(err)
		}
		if same {
			return secretstore.ErrIdentityCollision
		}
	}
	return nil
}

func foldRune(r rune) rune {
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}

func (r *passRing) sameDestination(a, b secretstore.Metadata) (bool, error) {
	left := filepath.Join(r.root, "env-vault", a.Service, a.Name+".gpg")
	right := filepath.Join(r.root, "env-vault", b.Service, b.Name+".gpg")
	for {
		leftInfo, leftErr := os.Stat(left)
		rightInfo, rightErr := os.Stat(right)
		if leftErr != nil && !os.IsNotExist(leftErr) {
			return false, leftErr
		}
		if rightErr != nil && !os.IsNotExist(rightErr) {
			return false, rightErr
		}
		if leftErr == nil || rightErr == nil {
			if leftErr != nil || rightErr != nil || !os.SameFile(leftInfo, rightInfo) {
				return false, nil
			}
			if !leftInfo.IsDir() {
				return true, nil
			}
			return r.ignoresCase(left)
		}
		if left == r.root || right == r.root {
			return false, secretstore.ErrPassUnavailable
		}
		left, right = filepath.Dir(left), filepath.Dir(right)
	}
}
