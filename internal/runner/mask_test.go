package runner

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func TestMaskAcrossWrites(t *testing.T) {
	a, b, c := testutil.EphemeralValue(t), testutil.EphemeralValue(t), testutil.EphemeralValue(t)
	single := a[:1]
	multi := a + "\n" + b
	for _, tc := range []struct {
		name     string
		secrets  []string
		in, want string
	}{
		{"prefix and full", []string{a, a + b}, a + b, maskMarker},
		{"nested", []string{b, a + b + c}, a + b + c, maskMarker},
		{"nested incomplete", []string{b, a + b + c}, a + b + c[:5], a + maskMarker + c[:5]},
		{"overlap", []string{a + b, b + c}, a + b + c, maskMarker},
		{"adjacent", []string{a, b}, a + b + a, strings.Repeat(maskMarker, 3)},
		{"self overlap", []string{a + a}, a + a + a, maskMarker},
		{"binary and multiline", []string{multi}, "\x00" + multi + "\xff", "\x00" + maskMarker + "\xff"},
		{"single byte", []string{single}, "(" + single + ")", "(" + maskMarker + ")"},
		{"partial at EOF", []string{a}, a[:10], a[:10]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patterns []pattern
			for _, value := range tc.secrets {
				patterns = append(patterns, compilePattern(value))
			}
			for split := 0; split <= len(tc.in); split++ {
				var dst bytes.Buffer
				w := newMaskWriter(&dst, patterns)
				for _, part := range []string{tc.in[:split], tc.in[split:]} {
					if n, err := w.Write([]byte(part)); err != nil || n != len(part) {
						t.Fatal("write failed")
					}
				}
				if w.finish() != nil || dst.String() != tc.want {
					t.Fatalf("incorrect mask at split %d", split)
				}
			}
		})
	}
}

func TestMaskPromptAndLongValue(t *testing.T) {
	v := strings.Repeat(testutil.EphemeralValue(t), 1600)[:65536]
	var dst bytes.Buffer
	w := newMaskWriter(&dst, []pattern{compilePattern(v)})
	if _, err := w.Write([]byte("prompt: ")); err != nil || dst.String() != "prompt: " {
		t.Fatal("unrelated prompt was buffered")
	}
	for i := range len(v) {
		if _, err := w.Write([]byte{v[i]}); err != nil {
			t.Fatal("write failed")
		}
	}
	if w.finish() != nil || dst.String() != "prompt: "+maskMarker {
		t.Fatal("long value was not fully masked")
	}
}

func TestMaskChainedOverlaps(t *testing.T) {
	a, b := testutil.EphemeralValue(t), testutil.EphemeralValue(t)
	c, d := testutil.EphemeralValue(t), testutil.EphemeralValue(t)
	var dst bytes.Buffer
	w := newMaskWriter(&dst, []pattern{compilePattern(c + d), compilePattern(a + b), compilePattern(b + c)})
	for _, v := range []byte(a + b + c + d) {
		if _, err := w.Write([]byte{v}); err != nil {
			t.Fatal("write failed")
		}
	}
	if w.finish() != nil || dst.String() != maskMarker {
		t.Fatal("chain of overlapping values left unmasked bytes")
	}
}

type shortSink struct{}

func (shortSink) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestMaskWriteFailure(t *testing.T) {
	v := testutil.EphemeralValue(t)
	w := newMaskWriter(shortSink{}, []pattern{compilePattern(v)})
	if _, err := w.Write([]byte(v)); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short write not reported")
	}
	w = newMaskWriter(shortSink{}, []pattern{compilePattern(v)})
	if _, err := w.Write([]byte(v[:2])); err != nil {
		t.Fatal("potential match written early")
	}
	if err := w.finish(); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("final write failure not reported")
	}
}

func TestMaskInterruptedStream(t *testing.T) {
	value := testutil.EphemeralValue(t)
	var dst bytes.Buffer
	w := newMaskWriter(&dst, []pattern{compilePattern(value)})
	src := io.MultiReader(strings.NewReader("log: "+value[:len(value)-1]), iotest.ErrReader(io.ErrClosedPipe))
	if _, err := io.Copy(w, src); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("expected a stream read error")
	}
	if w.finish() != nil || dst.String() != "log: " {
		t.Fatal("released unresolved bytes after an interrupted read")
	}
}

func TestMaskRepresentationsAcrossWrites(t *testing.T) {
	value := "Mixed Case/" + testutil.EphemeralValue(t)
	r := ResolveResult{
		Env:     []string{"ONE=" + value, "TWO=" + value, "EMPTY=", "OTHER=public"},
		Secrets: []ResolvedSecret{{Env: "ONE"}, {Env: "TWO"}, {Env: "EMPTY"}},
	}
	patterns := maskPatterns(r)
	seen := map[string]bool{}
	for _, p := range patterns {
		if p.value == "" || seen[p.value] {
			t.Fatal("empty or duplicate pattern")
		}
		seen[p.value] = true
	}
	for _, form := range representations(value) {
		var dst bytes.Buffer
		w := newMaskWriter(&dst, patterns)
		for i := range len(form) {
			if _, err := w.Write([]byte{form[i]}); err != nil {
				t.Fatal("encoded write failed")
			}
		}
		if w.finish() != nil || dst.String() != maskMarker {
			t.Fatal("split encoded value leaked")
		}
	}
	var dst bytes.Buffer
	w := newMaskWriter(&dst, patterns)
	lookalike := "public mixed+case%2f" + strings.ToLower(value[len("Mixed Case/"):])
	if _, err := w.Write([]byte(lookalike)); err != nil || w.finish() != nil || dst.String() != lookalike {
		t.Fatal("changed the case of unescaped letters or masked an inherited value")
	}
}

func BenchmarkMaskLog(b *testing.B) {
	for _, count := range []int{1, 8} {
		b.Run(string(rune('0'+count)), func(b *testing.B) {
			r := ResolveResult{}
			for i := range count {
				key := "TOKEN_" + string(rune('A'+i))
				r.Secrets = append(r.Secrets, ResolvedSecret{Env: key})
				r.Env = append(r.Env, key+"="+testutil.EphemeralValue(b))
			}
			data := bytes.Repeat([]byte("build step 2: processing request 200 OK\n"), 800)
			w := newMaskWriter(io.Discard, maskPatterns(r))
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := w.Write(data); err != nil {
					b.Fatal("write failed")
				}
			}
		})
	}
}
