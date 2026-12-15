//go:build !windows

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func TestMaskedClosedPipePreservesChildStatus(t *testing.T) {
	if os.Getenv("ENV_VAULT_CLOSED_PIPE_TEST") == "1" {
		value := testutil.EphemeralValue(t)
		result := ResolveResult{Env: []string{"MASK_PIPE=" + value}, Secrets: []ResolvedSecret{{Env: "MASK_PIPE"}}}
		code, err := (CommandRunner{Stdout: os.Stdout}).RunResolved(context.Background(),
			[]string{"sh", "-c", "echo progress; exit 7"}, result, false)
		if err != nil {
			os.Exit(1)
		}
		os.Exit(code)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read.Close()
	defer write.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMaskedClosedPipePreservesChildStatus$")
	cmd.Env = []string{"ENV_VAULT_CLOSED_PIPE_TEST=1", "PATH=/usr/bin:/bin"}
	cmd.Stdout = write
	if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 7 {
		t.Fatal("a closed output pipe lost the direct child's exit status")
	}
}

func TestChildKilledBySignalReportsTheSignal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code, err := (CommandRunner{Stdout: &stdout, Stderr: &stderr}).Run(context.Background(),
		[]string{"sh", "-c", `kill -TERM $$`}, []string{"PATH=/bin:/usr/bin"})
	var status *apperrors.ExitStatus
	if !errors.As(err, &status) || status.Signal != syscall.SIGTERM {
		t.Fatalf("err = %v, want exit status carrying SIGTERM", err)
	}
	if want := 128 + int(syscall.SIGTERM); code != want || status.Code != want {
		t.Fatalf("code = %d, status code = %d, want %d", code, status.Code, want)
	}
}

// TestSignalLoggerHelper runs in a separate copy of the test binary. It
// handles signals directly, without shell traps or sleep subprocesses. Each
// unbuffered log write acknowledges one received signal.
func TestSignalLoggerHelper(t *testing.T) {
	dir := os.Getenv("ENV_VAULT_RUNNER_SIGNAL_LOGGER_DIR")
	if dir == "" {
		return
	}
	log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(2)
	}
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGQUIT, syscall.SIGTERM)
	if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
		os.Exit(2)
	}
	exit := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(exit)
	}()
	for {
		select {
		case sig := <-signals:
			name := map[os.Signal]string{os.Interrupt: "int", syscall.SIGQUIT: "quit", syscall.SIGTERM: "term"}[sig]
			if _, err := fmt.Fprintln(log, name); err != nil {
				os.Exit(2)
			}
		case <-exit:
			if err := log.Close(); err != nil {
				os.Exit(2)
			}
			os.Exit(0)
		}
	}
}

// startSignalLogger starts a child that acknowledges each signal in a log
// file. Closing its input ends it after the test has observed the signals.
// With ownGroup it starts in a new process group.
func startSignalLogger(t *testing.T, ownGroup bool) (*exec.Cmd, string, io.WriteCloser) {
	t.Helper()
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	log := filepath.Join(dir, "log")
	child := exec.Command(os.Args[0], "-test.run=^TestSignalLoggerHelper$")
	child.Env = append(os.Environ(), "ENV_VAULT_RUNNER_SIGNAL_LOGGER_DIR="+dir)
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = input.Close() })
	if ownGroup {
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	waitFor(t, func() bool { _, err := os.Stat(ready); return err == nil }, "child readiness")
	return child, log, input
}

func waitFor(t *testing.T, done func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func logged(log string) string {
	data, _ := os.ReadFile(log)
	return strings.TrimSpace(string(data))
}

// withTerminalForeground stands in for a controlling terminal whose
// foreground group is the test's own process group, or for no terminal.
func withTerminalForeground(t *testing.T, foreground bool) {
	t.Helper()
	old := terminalForegroundGroup
	terminalForegroundGroup = func() (int, bool) { return syscall.Getpgrp(), foreground }
	t.Cleanup(func() { terminalForegroundGroup = old })
}

func stopSignalLogger(t *testing.T, child *exec.Cmd, input io.WriteCloser, log string, ch chan os.Signal, observe time.Duration) {
	t.Helper()
	ch <- syscall.SIGTERM
	waitFor(t, func() bool { return strings.Contains(logged(log), "term") }, "forwarded SIGTERM")
	// For the absence check, stay alive briefly after TERM is acknowledged:
	// Unix does not promise delivery order across different signal numbers.
	time.Sleep(observe)
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- child.Wait() }()
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("signal logger: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = child.Process.Kill()
		<-waited
		t.Fatal("signal logger did not exit after closing its input")
	}
}

// In a terminal's foreground group the terminal delivers SIGINT and SIGQUIT to
// the child itself, so forwarding them would deliver each twice.
func TestForwardSignalsSkipsInterruptsTheTerminalAlreadyDelivered(t *testing.T) {
	withTerminalForeground(t, true)
	child, log, input := startSignalLogger(t, false)
	ch := make(chan os.Signal, 4)
	t.Cleanup(forwardSignals(child.Process, ch))
	ch <- os.Interrupt
	ch <- syscall.SIGQUIT
	stopSignalLogger(t, child, input, log, ch, 50*time.Millisecond)
	if got := logged(log); got != "term" {
		t.Fatalf("child received %q, want only term", got)
	}
}

// Without a terminal, SIGINT and SIGQUIT come from a service manager or a
// script, and only env-vault receives them, so they must be forwarded.
func TestForwardSignalsPassesInterruptsWithoutATerminal(t *testing.T) {
	withTerminalForeground(t, false)
	child, log, input := startSignalLogger(t, false)
	ch := make(chan os.Signal, 4)
	t.Cleanup(forwardSignals(child.Process, ch))
	ch <- os.Interrupt
	waitFor(t, func() bool { return logged(log) == "int" }, "forwarded SIGINT")
	ch <- syscall.SIGQUIT
	waitFor(t, func() bool { return logged(log) == "int\nquit" }, "forwarded SIGQUIT")
	stopSignalLogger(t, child, input, log, ch, 0)
	if got := logged(log); got != "int\nquit\nterm" {
		t.Fatalf("child received %q, want int, quit, term", got)
	}
}

// A child that left env-vault's process group, for example with setsid, is
// not in the terminal's foreground group, so only forwarding reaches it.
func TestForwardSignalsPassesInterruptsToAChildInAnotherGroup(t *testing.T) {
	withTerminalForeground(t, true)
	child, log, input := startSignalLogger(t, true)
	ch := make(chan os.Signal, 4)
	t.Cleanup(forwardSignals(child.Process, ch))
	ch <- os.Interrupt
	waitFor(t, func() bool { return logged(log) == "int" }, "forwarded SIGINT")
	ch <- syscall.SIGQUIT
	waitFor(t, func() bool { return logged(log) == "int\nquit" }, "forwarded SIGQUIT")
	stopSignalLogger(t, child, input, log, ch, 0)
	if got := logged(log); got != "int\nquit\nterm" {
		t.Fatalf("child received %q, want int, quit, term", got)
	}
}

func TestIgnoredAtStartSeesAnInheritedIgnoredSignal(t *testing.T) {
	if os.Getenv("ENV_VAULT_RUNNER_IGNORED_AT_START") == "1" {
		signalNotifications() // env-vault subscribes before it may exit by signal
		if ignoredAtStart[syscall.SIGHUP] {
			os.Exit(7)
		}
		os.Exit(8)
	}
	cases := map[string]int{`trap '' HUP; `: 7}
	if !ignoredAtStart[syscall.SIGHUP] {
		// Under nohup the helper inherits SIGHUP ignored even without a trap.
		cases[``] = 8
	}
	for trap, want := range cases {
		cmd := exec.Command("sh", "-c", trap+`exec "$0" -test.run='^TestIgnoredAtStartSeesAnInheritedIgnoredSignal$'`, os.Args[0])
		cmd.Env = append(os.Environ(), "ENV_VAULT_RUNNER_IGNORED_AT_START=1")
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != want {
			t.Fatalf("trap %q: helper err = %v, want exit %d", trap, err, want)
		}
	}
}

// TestChildKeepsASignalIgnoredAtStart runs env-vault's runner in a helper that
// inherited SIGHUP or SIGINT as ignored, as under nohup or in a script's
// background job, and has the child send that signal to itself.
func TestChildKeepsASignalIgnoredAtStart(t *testing.T) {
	if name := os.Getenv("ENV_VAULT_RUNNER_CHILD_SIGNAL"); name != "" {
		code, _ := (CommandRunner{}).Run(context.Background(),
			[]string{"sh", "-c", "kill -" + name + " $$; exit 9"}, []string{"PATH=/bin:/usr/bin"})
		os.Exit(code)
	}
	for name, sig := range map[string]syscall.Signal{"HUP": syscall.SIGHUP, "INT": syscall.SIGINT} {
		cases := map[string]int{"trap '' " + name + "; ": 9}
		if !ignoredAtStart[sig] {
			// Without the ignore the child dies by its own signal, which shows
			// the signal does reach it.
			cases[""] = 128 + int(sig)
		}
		for trap, want := range cases {
			cmd := exec.Command("sh", "-c", trap+`exec "$0" -test.run='^TestChildKeepsASignalIgnoredAtStart$'`, os.Args[0])
			cmd.Env = append(os.Environ(), "ENV_VAULT_RUNNER_CHILD_SIGNAL="+name)
			err := cmd.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != want {
				t.Fatalf("%s, trap %q: helper err = %v, want exit %d", name, trap, err, want)
			}
		}
	}
}

func TestExitBySignalEndsTheProcessWithThatSignal(t *testing.T) {
	if os.Getenv("ENV_VAULT_RUNNER_EXIT_BY_SIGNAL") == "1" {
		ExitBySignal(syscall.SIGTERM)
		os.Exit(3)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExitBySignalEndsTheProcessWithThatSignal$")
	cmd.Env = append(os.Environ(), "ENV_VAULT_RUNNER_EXIT_BY_SIGNAL=1")
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("helper err = %v, want it killed by a signal", err)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
		t.Fatalf("helper status = %v, want killed by SIGTERM", exitErr.ProcessState)
	}
}

func TestSignalNameUsesTheConventionalName(t *testing.T) {
	for sig, want := range map[os.Signal]string{
		syscall.SIGTERM:     "SIGTERM",
		syscall.SIGKILL:     "SIGKILL",
		syscall.SIGUSR1:     "SIGUSR1",
		syscall.Signal(200): syscall.Signal(200).String(),
	} {
		if got := SignalName(sig); got != want {
			t.Errorf("SignalName(%d)=%q, want %q", sig, got, want)
		}
	}
}
