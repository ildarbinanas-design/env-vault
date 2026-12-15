//go:build !windows

package runner

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ignoredAtStart records whether env-vault inherited SIGHUP or SIGINT as
// ignored, as under nohup. Go keeps only these two ignored, and
// signal.Notify clears that state, so it is read at package start.
var ignoredAtStart = map[syscall.Signal]bool{
	syscall.SIGHUP: signal.Ignored(syscall.SIGHUP),
	syscall.SIGINT: signal.Ignored(syscall.SIGINT),
}

// terminalForegroundGroup is a variable so tests can stand in for a terminal.
var terminalForegroundGroup = foregroundGroupOfTerminal

// With filtered output, env-vault writes to the downstream pipe instead
// of the child. Receive SIGPIPE locally so the copy reports EPIPE and we
// still wait for the child. Never forward our own write failure to it.
func handleBrokenPipe() func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGPIPE)
	return func() { signal.Stop(ch) }
}

// foregroundGroupOfTerminal returns the foreground process group of
// env-vault's controlling terminal, if it has one.
func foregroundGroupOfTerminal() (int, bool) {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return 0, false
	}
	defer tty.Close()
	group, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
	return group, err == nil
}

// terminalDelivered reports whether the terminal already sent Ctrl+C or
// Ctrl+\ to the child. A terminal signals its whole foreground process group,
// so that holds only when env-vault and the child are both in that group.
func terminalDelivered(child int) bool {
	group, ok := terminalForegroundGroup()
	if !ok || group != syscall.Getpgrp() {
		return false
	}
	childGroup, err := syscall.Getpgid(child)
	return err == nil && childGroup == group
}

func signalNotifications() chan os.Signal {
	ch := make(chan os.Signal, 4)
	signals := []os.Signal{syscall.SIGTERM, syscall.SIGQUIT}
	// A SIGHUP or SIGINT inherited as ignored stays ignored: subscribing would
	// install a handler, and the child would start with the default action
	// instead of the ignore that nohup or the shell set up for it.
	for _, s := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT} {
		if !ignoredAtStart[s] {
			signals = append(signals, s)
		}
	}
	signal.Notify(ch, signals...)
	return ch
}

func stopSignalNotifications(ch chan os.Signal) {
	signal.Stop(ch)
	close(ch)
}

func forwardSignals(process *os.Process, ch chan os.Signal) func() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sig := range ch {
			// While env-vault and the child share the terminal's foreground
			// group, a SIGINT or SIGQUIT is taken to come from the terminal,
			// which already delivered it to the child; forwarding would
			// deliver it twice. A kill aimed only at env-vault is skipped
			// too, since the sender cannot be told apart. Without a
			// terminal, or when the child left the group, they are forwarded.
			if (sig == os.Interrupt || sig == syscall.SIGQUIT) && terminalDelivered(process.Pid) {
				continue
			}
			_ = process.Signal(sig)
		}
	}()
	return func() {
		stopSignalNotifications(ch)
		<-done
	}
}

// SignalName returns the conventional name of sig, such as "SIGTERM", or
// Go's description of it when the name is unknown.
func SignalName(sig os.Signal) string {
	if s, ok := sig.(syscall.Signal); ok {
		if name := unix.SignalName(s); name != "" {
			return name
		}
	}
	return sig.String()
}

// terminatingSignal reports the signal that killed the child, if any.
func terminatingSignal(state *os.ProcessState) (syscall.Signal, bool) {
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return 0, false
	}
	return status.Signal(), true
}

// ExitBySignal ends env-vault with the signal that killed its child, so a
// calling shell sees the same kind of death it would see without env-vault
// (for example, an interrupted loop stops). It returns only when the signal
// cannot end the process that way; the caller then exits with 128+n.
func ExitBySignal(sig os.Signal) {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return
	}
	switch s {
	case syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM, syscall.SIGKILL:
	default:
		// Go turns other signals into a stack dump or ignores them.
		return
	}
	// An ignored signal cannot end the process, and PID 1 (a container
	// without an init) does not receive default-action signals from itself.
	if ignoredAtStart[s] || os.Getpid() == 1 {
		return
	}
	signal.Reset(s)
	if syscall.Kill(os.Getpid(), s) != nil {
		return
	}
	time.Sleep(time.Second)
}
