//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/output"
	"golang.org/x/sys/unix"
)

func TestExecMetadataWarningAfterStreamFailure(t *testing.T) {
	setupExecPipe(t)
	for _, tc := range []struct {
		name, script string
		code         int
	}{
		{"inherited", "sleep 6 & exit 7", 7},
		{"blocked-copy", "printf progress; exit 7", 7},
		{"closed-result", "exit 0", 1},
		{"blocked-result", "exit 0", 1},
		{"blocked-copy-and-result", "printf progress; exit 0", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := execPipeCommand(t, "--json", "--verbose", "--output", t.TempDir(), "exec", "--secret", "test:MASKED", "--", "sh", "-c", tc.script)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			switch tc.name {
			case "closed-result":
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				r.Close()
				defer w.Close()
				cmd.Stdout = w
			case "inherited":
				// Only the descendant holds the child pipes open.
			default:
				cmd.Stdout = stalledPipe(t)
			}
			start := time.Now()
			err := cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || time.Since(start) > 8*time.Second {
				t.Fatalf("want bounded exit %d, got %v", tc.code, err)
			}
			if stderr.String() != "OUTPUT_WRITE_FAILED: path is not a regular file\n" {
				t.Fatalf("got %d metadata warnings, want one", strings.Count(stderr.String(), "OUTPUT_WRITE_FAILED:"))
			}
		})
	}
}

func TestExecOwnOutputStalls(t *testing.T) {
	setupExecPipe(t)
	for _, tc := range []struct {
		name string
		code int
	}{
		{"json", 1},
		{"verbose", 7},
		{"verbose-with-json", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := t.TempDir()
			exit := "exit 0"
			if tc.name == "verbose" {
				exit = "exit 7"
			}
			if tc.name == "json" {
				path = filepath.Join(path, "meta.json")
			}
			cmd := execPipeCommand(t, "--verbose", "--output", path, "--json", "exec", "--secret", "test:MASKED", "--", "sh", "-c", exit)
			var machine bytes.Buffer
			if tc.name == "json" {
				cmd.Stdout = stalledPipe(t)
			} else {
				cmd.Stderr, cmd.Stdout = stalledPipe(t), &machine
			}
			start := time.Now()
			err := cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || time.Since(start) > 8*time.Second {
				t.Fatalf("want bounded exit %d, got %v", tc.code, err)
			}
			switch tc.name {
			case "json":
				env := readEnvelopeFile(t, path)
				if env.OK || env.Error == nil || env.Error.Code != apperrors.CodeRuntimeError {
					t.Fatal("stdout failure missing from metadata")
				}
			case "verbose-with-json":
				var env output.Envelope
				if json.Unmarshal(machine.Bytes(), &env) != nil || !env.OK || env.Command != "exec" {
					t.Fatal("blocked warning suppressed success envelope")
				}
			}
		})
	}
}

func TestExecInterruptedDiagnostics(t *testing.T) {
	setupExecPipe(t)
	want := output.ErrorObject{
		Code:        apperrors.CodeRuntimeError,
		Message:     "Command exited successfully but output was interrupted",
		Remediation: "Check the output reader before running another command",
	}
	for _, tc := range []struct {
		name, flag, script string
	}{
		{"human", "", "printf progress"},
		{"json", "--json", "sleep 6 & exit 0"},
		{"jsonl", "--jsonl", "printf progress >&2"},
		{"closed", "", "printf progress"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			args := []string{"exec", "--secret", "test:MASKED", "--", "sh", "-c", tc.script}
			if tc.flag != "" {
				args = append([]string{tc.flag}, args...)
			}
			cmd := execPipeCommand(t, args...)
			var diagnostic bytes.Buffer
			switch tc.name {
			case "human":
				cmd.Stdout, cmd.Stderr = stalledPipe(t), &diagnostic
			case "closed":
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				r.Close()
				defer w.Close()
				cmd.Stdout, cmd.Stderr = stalledPipe(t), w
			case "json":
				// The descendant inherits the pipes, but neither terminal
				// destination is blocked.
				cmd.Stdout = &diagnostic
			case "jsonl":
				cmd.Stdout, cmd.Stderr = &diagnostic, stalledPipe(t)
			}
			start := time.Now()
			err := cmd.Run()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || time.Since(start) > 8*time.Second {
				t.Fatalf("want bounded stream failure, got %v", err)
			}
			switch tc.name {
			case "human":
				if diagnostic.String() != "code="+want.Code+"\nmessage="+want.Message+"\nremediation="+want.Remediation+"\n" {
					t.Fatal("missing or incorrect stream failure on available stderr")
				}
			case "json", "jsonl":
				var env output.Envelope
				if json.Unmarshal(diagnostic.Bytes(), &env) != nil || env.OK || env.Command != "exec" || env.Error == nil || *env.Error != want {
					t.Fatal("missing or incorrect stream failure on available stdout")
				}
			}
		})
	}
}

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
