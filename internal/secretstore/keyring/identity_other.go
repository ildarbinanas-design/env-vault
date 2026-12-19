//go:build !windows

package keyring

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

// Keep a representative of every canonical spelling on macOS, even if a
// different case variant came first. On a case-sensitive volume that first
// entry can be distinct while the next two collide. Only comparison keys
// are normalized. The original records still supply every filesystem path.
type passIdentityIndex struct {
	canonical map[string]int
	folded    map[string]int
}

func (seen passIdentityIndex) candidate(i int, record secretstore.Metadata) (previous int, sameSpelling bool) {
	service := record.Service
	if seen.canonical != nil {
		service = norm.NFD.String(service)
	}
	key := service + "\x00" + record.Name
	if seen.canonical != nil {
		if previous, found := seen.canonical[key]; found {
			return previous, true
		}
		seen.canonical[key] = i
	}
	key = strings.Map(foldRune, key)
	if previous, found := seen.folded[key]; found {
		return previous, false
	}
	seen.folded[key] = i
	return -1, false
}

// Candidate aliases need a filesystem check only when pass wins selection.
// Native keychains keep their own exact service and name semantics.
func (s Store) ValidateIdentities(records []secretstore.Metadata) error {
	seen := passIdentityIndex{folded: make(map[string]int, len(records))}
	if runtime.GOOS == "darwin" {
		seen.canonical = make(map[string]int, len(records))
	}
	for i, current := range records {
		previous, sameSpelling := seen.candidate(i, current)
		if previous == -1 {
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
			return pass.sameDestination(records[previous], current, sameSpelling)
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

func (r *passRing) sameDestination(a, b secretstore.Metadata, sameSpelling bool) (bool, error) {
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
			if !leftInfo.IsDir() || sameSpelling {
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
