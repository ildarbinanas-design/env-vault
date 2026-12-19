//go:build unix

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"golang.org/x/sys/unix"
)

// Fill a private pipe, restore blocking mode and keep its reader open.
func stalledPipe(t *testing.T) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	fd := int(w.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	var buf [4096]byte
	for _, size := range []int{len(buf), 1} {
		for {
			_, err := unix.Write(fd, buf[:size])
			if errors.Is(err, unix.EAGAIN) {
				break
			}
			if err != nil && !errors.Is(err, unix.EINTR) {
				t.Fatal(err)
			}
		}
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestExecStalledPipe(t *testing.T) {
	setupExecPipe(t)
	for _, tc := range []struct {
		name, script, errorCode string
		code                    int
		interrupt               bool
	}{
		{"timeout", "printf progress; printf progress >&2; exit 7", apperrors.CodeCommandFailed, 7, false},
		{"success", "printf progress; exit 0", apperrors.CodeRuntimeError, 1, false},
		{"interrupted", "printf progress >&2; exit 0", apperrors.CodeRuntimeError, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := stalledPipe(t)
			fd := w.Fd()
			path := filepath.Join(t.TempDir(), "meta.json")
			cmd := execPipeCommand(t, "--json", "--output", path, "exec", "--secret", "test:MASKED", "--", "sh", "-c", "echo $$ > child.pid; "+tc.script)
			cmd.Dir = filepath.Dir(path)
			cmd.Stdout, cmd.Stderr = w, w
			started := time.Now()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			// Wait until the direct child has been reaped. Sending the
			// signal while the child is alive tests forwarding instead.
			deadline := time.Now().Add(4 * time.Second)
			for {
				data, _ := os.ReadFile(filepath.Join(cmd.Dir, "child.pid"))
				pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
				if err == nil && pid > 0 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("child did not finish")
				}
				time.Sleep(10 * time.Millisecond)
			}
			start := time.Now()
			if tc.interrupt {
				if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			}
			_ = cmd.Wait()
			if cmd.ProcessState.ExitCode() != tc.code {
				t.Fatalf("got %v, want exit %d", cmd.ProcessState, tc.code)
			}
			if !tc.interrupt && (time.Since(started) < 5*time.Second || time.Since(start) > 9*time.Second) {
				t.Fatal("expected one five-second wait after child exit")
			}
			if tc.interrupt && time.Since(start) > 3*time.Second {
				t.Fatal("signal did not interrupt the drain")
			}
			env := readEnvelopeFile(t, path)
			if env.Error == nil || env.Error.Code != tc.errorCode {
				t.Error("wrong metadata after stalled output")
			}
			if flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0); err != nil || flags&unix.O_NONBLOCK != 0 {
				t.Error("runner changed caller's descriptor flags")
			}
		})
	}
}
