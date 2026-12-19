package runner

import (
	"io"
	"os"
	"os/exec"
	"reflect"
	"sync"
	"time"
)

// Preserve os/exec's serialization when the streams share a writer.
type sharedWriter struct {
	mu  sync.Mutex
	dst io.Writer
}

func (s *sharedWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dst.Write(p)
}

type maskedPipe struct {
	reader, writer *os.File
	filter         *maskWriter
}

type maskedOutput struct {
	pipes []maskedPipe
	done  chan error
}

// Own the child pipes so cmd.Wait can report the direct child's exit even
// while a copy is blocked writing to the caller. Cmd.WaitDelay alone waits
// for those writes after closing the read ends.
func (m *maskedOutput) prepare(cmd *exec.Cmd, patterns []pattern) error {
	if cmd.Stdout != nil && reflect.ValueOf(cmd.Stdout).Comparable() && cmd.Stdout == cmd.Stderr {
		shared := &sharedWriter{dst: cmd.Stdout}
		cmd.Stdout, cmd.Stderr = shared, shared
	}
	for _, dst := range []*io.Writer{&cmd.Stdout, &cmd.Stderr} {
		if *dst == nil {
			continue
		}
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		m.pipes = append(m.pipes, maskedPipe{r, w, newMaskWriter(*dst, patterns)})
		*dst = w
	}
	return nil
}

func (m *maskedOutput) close() {
	for _, p := range m.pipes {
		p.writer.Close()
		p.reader.Close()
	}
}

func (m *maskedOutput) start() {
	if len(m.pipes) == 0 {
		return
	}
	m.done = make(chan error, len(m.pipes))
	for _, p := range m.pipes {
		p.writer.Close() // The child now owns the only write end.
		go func() {
			_, err := p.filter.ReadFrom(p.reader)
			p.reader.Close() // A failed destination must wake a writing child.
			m.done <- err
		}()
	}
}

func (m *maskedOutput) wait(signals <-chan os.Signal, abandon func()) error {
	if len(m.pipes) == 0 {
		return nil
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	var first error
	remaining := len(m.pipes)
	for remaining > 0 {
		select {
		case err := <-m.done:
			if first == nil {
				first = err
			}
			remaining--
			continue
		case <-timer.C:
		case <-signals:
		}
		// Prefer a completed drain if the last copies and cancellation
		// became ready together. Only this goroutine consumes results.
		if len(m.done) == remaining {
			signals = nil
			continue
		}
		// A signal came in after the child exited or the shared deadline
		// expired. Never flush a possible secret prefix on forced close.
		m.close()
		if abandon != nil {
			abandon()
		} else {
			// In-process callers may reuse their writers. Join all copies
			// even if a custom io.Writer does not support cancellation.
			for range remaining {
				<-m.done
			}
		}
		return exec.ErrWaitDelay
	}
	return first
}
