package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func execMaskForms(value string) []string {
	raw := []byte(value)
	forms := []string{value}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		forms = append(forms, enc.EncodeToString(raw))
	}
	lower := hex.EncodeToString(raw)
	for _, digits := range []string{lower, strings.ToUpper(lower)} {
		forms = append(forms, digits, "0x"+digits, "0X"+digits)
	}
	escape := regexp.MustCompile(`%[0-9A-F]{2}`)
	full := "%" + strings.ReplaceAll(fmt.Sprintf("% X", raw), " ", "%")
	for _, encoded := range []string{url.QueryEscape(value), url.PathEscape(value), full} {
		forms = append(forms, encoded, escape.ReplaceAllStringFunc(encoded, strings.ToLower))
	}
	return forms
}

func TestExecEncodedMask(t *testing.T) {
	setupExecMetadata(t)
	for _, mode := range []string{"default", "no-mask"} {
		t.Run(mode, func(t *testing.T) {
			// The first two triples force / and + in Base64. The total length
			// requires padding, and the space and + distinguish query from path.
			value := "aa?aa> /+%:Ж" + testutil.EphemeralValue(t)
			var stdout, stderr bytes.Buffer
			app := newApp(strings.NewReader(""), &stdout, &stderr)
			app.currentEnv = []string{"MASK_PARENT=encoded"}
			app.wrapStore = func(base secretstore.Store) secretstore.Store {
				return execMaskStore{base, map[string]string{"value": value}}
			}
			args := []string{"exec", "--secret", "value:MASK_ENCODED"}
			forms := execMaskForms(value)
			want := strings.Repeat("[REDACTED]\n", len(forms))
			if mode == "no-mask" {
				args = append(args, "--no-mask")
				want = strings.Join(forms, "\n") + "\n"
			}
			args = append(args, "--", os.Args[0], "-test.run=^TestExecEncodedMaskChild$", "--", "encoded-mask-child")
			if code := app.run(args); code != 0 {
				t.Fatalf("child status = %d, want 0", code)
			}
			if stdout.String() != "out:"+want || stderr.String() != "err:"+want {
				t.Fatal("unexpected encoded child output")
			}
		})
	}
}

func TestExecEncodedMaskChild(t *testing.T) {
	if len(os.Args) != 4 || os.Args[2] != "--" || os.Args[3] != "encoded-mask-child" || os.Getenv("MASK_PARENT") != "encoded" {
		return
	}
	lines := strings.Join(execMaskForms(os.Getenv("MASK_ENCODED")), "\n")
	fmt.Fprintln(os.Stdout, "out:"+lines)
	fmt.Fprintln(os.Stderr, "err:"+lines)
	os.Exit(0)
}
