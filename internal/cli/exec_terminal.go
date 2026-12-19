package cli

import (
	"bytes"
	"os"
	"time"
)

// Only RunAndExit may leave a blocked OS write to process exit. Never change
// the blocking mode on descriptors shared with the caller. The budget counts
// terminal writes only, so file metadata is still published synchronously.
type exitTerminal struct {
	file      *os.File
	remaining time.Duration
	signals   <-chan os.Signal
}

func (w *exitTerminal) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return 0, os.ErrDeadlineExceeded
	}
	type result struct {
		n   int
		err error
	}
	start := time.Now()
	timer := time.NewTimer(w.remaining)
	defer timer.Stop()
	done := make(chan result, 1)
	// The encoder may reuse p after a timeout. Capture only the destination
	// and owned bytes, never the mutable budget or caller's buffer.
	file, data := w.file, bytes.Clone(p)
	go func() {
		n, err := file.Write(data)
		done <- result{n, err}
	}()
	select {
	case r := <-done:
		w.remaining -= time.Since(start)
		return r.n, r.err
	case <-w.signals:
	case <-timer.C:
	}
	w.remaining = 0
	return 0, os.ErrDeadlineExceeded
}
