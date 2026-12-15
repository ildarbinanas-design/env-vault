package runner

import (
	"bufio"
	"io"
)

// Each pattern has a KMP prefix table. A mismatch preserves any suffix
// which is itself a prefix, including after a complete match.
type pattern struct {
	value  string
	prefix []int
}

func compilePattern(value string) pattern {
	p := pattern{value: value, prefix: make([]int, len(value))}
	for i := 1; i < len(value); i++ {
		p.prefix[i] = p.advance(p.prefix[i-1], value[i])
	}
	return p
}

func (p pattern) advance(n int, b byte) int {
	for n > 0 && p.value[n] != b {
		n = p.prefix[n-1]
	}
	if p.value[n] == b {
		n++
	}
	return n
}

const maskMarker = "[REDACTED]"

// Hold only bytes that can still begin a match. A match marks its start,
// so even a short secret inside a longer one cannot reveal either end.
// Span lengths let us merge overlaps without rescanning the matched bytes.
type pendingByte struct {
	b    byte
	span int
}

type maskWriter struct {
	out        *bufio.Writer
	patterns   []pattern
	matched    []int
	ring       []pendingByte
	head, size int
	covered    int // bytes remaining in a redaction already started
}

func newMaskWriter(dst io.Writer, patterns []pattern) *maskWriter {
	longest := 0
	for _, p := range patterns {
		longest = max(longest, len(p.value))
	}
	return &maskWriter{
		out: bufio.NewWriter(dst), patterns: patterns,
		matched: make([]int, len(patterns)), ring: make([]pendingByte, longest),
	}
}

func (w *maskWriter) Write(data []byte) (int, error) {
	for i, b := range data {
		w.ring[(w.head+w.size)%len(w.ring)] = pendingByte{b: b}
		w.size++
		keep := 0
		for j, p := range w.patterns {
			n := p.advance(w.matched[j], b)
			if n == len(p.value) {
				start := &w.ring[(w.head+w.size-n)%len(w.ring)]
				start.span = max(start.span, n)
				n = p.prefix[n-1]
			}
			w.matched[j] = n
			keep = max(keep, n)
		}
		if err := w.drain(keep); err != nil {
			return i, err
		}
	}
	// A prompt or progress update may have no newline.
	return len(data), w.out.Flush()
}

func (w *maskWriter) drain(keep int) error {
	for w.size > keep {
		next := w.ring[w.head]
		if w.covered == 0 && next.span > 0 {
			if _, err := w.out.WriteString(maskMarker); err != nil {
				return err
			}
		}
		w.covered = max(w.covered, next.span)
		if w.covered > 0 {
			w.covered--
		} else if err := w.out.WriteByte(next.b); err != nil {
			return err
		}
		w.ring[w.head] = pendingByte{}
		w.head = (w.head + 1) % len(w.ring)
		w.size--
	}
	return nil
}

func (w *maskWriter) finish() error {
	defer clear(w.ring)
	if err := w.drain(0); err != nil {
		return err
	}
	return w.out.Flush()
}
