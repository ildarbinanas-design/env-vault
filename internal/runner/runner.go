package runner

import (
	"context"
	stderrors "errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
)

type CommandRunner struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// FinishOutput is only for the CLI process entry point. It takes over
	// signal handling and limits final terminal writes until process exit.
	FinishOutput func(time.Duration, <-chan os.Signal)
}

// ValidateArgv checks the invocation before any profile or secret lookups.
// Validate the executable itself only after resolving the mappings.
func ValidateArgv(argv []string) error {
	if len(argv) == 0 || argv[0] == "" {
		return apperrors.Usage("exec", "Command is missing after --", "Run: env-vault exec [profile] -- <cmd> [args...]")
	}
	return nil
}

func (r CommandRunner) Validate(argv []string) error {
	if err := ValidateArgv(argv); err != nil {
		return err
	}
	return validateExecutable(argv[0])
}

func (r CommandRunner) Run(ctx context.Context, argv []string, env []string) (int, error) {
	return r.run(ctx, argv, env, nil)
}

// RunResolved uses the environment already prepared by Resolve. In particular,
// an absent optional mapping must never select an inherited value for masking.
func (r CommandRunner) RunResolved(ctx context.Context, argv []string, resolved ResolveResult, noMask bool) (int, error) {
	if noMask || len(resolved.Secrets) == 0 {
		return r.Run(ctx, argv, resolved.Env)
	}
	return r.run(ctx, argv, resolved.Env, maskPatterns(resolved))
}

func (r CommandRunner) run(ctx context.Context, argv []string, env []string, patterns []pattern) (int, error) {
	if err := r.Validate(argv); err != nil {
		return 0, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = env
	cmd.Stdin = r.Stdin
	cmd.Stdout = r.Stdout
	cmd.Stderr = r.Stderr
	var output maskedOutput
	if len(patterns) != 0 {
		stopPipe := HandleBrokenPipe()
		defer stopPipe()
		defer output.close()
		if err := output.prepare(cmd, patterns); err != nil {
			return apperrors.ExitRuntimeError, apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to prepare command output", "Check available file descriptors", apperrors.ExitRuntimeError, err)
		}
	}
	// Subscribe before Start so a fast child cannot become ready while the
	// parent still has the default signal disposition.
	signals := signalNotifications()
	if err := cmd.Start(); err != nil {
		stopSignalNotifications(signals)
		if runtime.GOOS != "windows" && stderrors.Is(err, syscall.EACCES) {
			return apperrors.ExitCommandNotExecutable, notExecutable(argv[0])
		}
		if stderrors.Is(err, exec.ErrNotFound) {
			return apperrors.ExitCommandNotFound, apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+argv[0], "Check the command name or PATH", apperrors.ExitCommandNotFound)
		}
		remediation := "Check command permissions and arguments"
		if stderrors.Is(err, syscall.E2BIG) {
			remediation = "The environment exceeds the operating system limit; reduce the size or number of secrets"
		}
		return apperrors.ExitRuntimeError, apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to start command", remediation, apperrors.ExitRuntimeError, err)
	}
	output.start()
	err := waitForChild(cmd, signals)
	deadline := time.Now().Add(5 * time.Second)
	copyErr := output.wait(signals, deadline, r.FinishOutput != nil)
	if r.FinishOutput == nil {
		stopSignalNotifications(signals)
	} else {
		remaining := time.Until(deadline)
		if copyErr == exec.ErrWaitDelay {
			// A stalled or interrupted drain must not start a second
			// five-second wait. Give a successful child's stream error a
			// brief chance to reach a working destination.
			remaining = 0
			if err == nil {
				remaining = 100 * time.Millisecond
			}
		}
		r.FinishOutput(remaining, signals)
	}
	if err == nil {
		if stderrors.Is(copyErr, exec.ErrWaitDelay) {
			return apperrors.ExitRuntimeError, apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Command exited successfully but output was interrupted", "Check the output reader before running another command", apperrors.ExitRuntimeError, copyErr)
		}
		err = copyErr
	}
	if err != nil {
		var exitErr *exec.ExitError
		if stderrors.As(err, &exitErr) {
			if sig, ok := terminatingSignal(exitErr.ProcessState); ok {
				code := 128 + int(sig)
				return code, &apperrors.ExitStatus{Code: code, Signal: sig}
			}
			return exitErr.ExitCode(), nil
		}
		return apperrors.ExitRuntimeError, apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Command failed", "Inspect the child process error", apperrors.ExitRuntimeError, err)
	}
	return apperrors.ExitSuccess, nil
}

// Keep the same signal subscription through the transition from forwarding
// to cancelling a stalled drain. There is no child to signal after Wait.
func waitForChild(cmd *exec.Cmd, signals chan os.Signal) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case sig := <-signals:
			if stderrors.Is(forwardSignal(cmd.Process, sig), os.ErrProcessDone) {
				// Wait has reaped the child but has yet to hand us the
				// result. Leave a cancellation pending for the drain.
				select {
				case signals <- sig:
				default:
				}
				return <-done
			}
		case err := <-done:
			return err
		}
	}
}

func notExecutable(name string) error {
	return apperrors.New("exec", apperrors.CodeCommandNotExecutable, "Command is not executable: "+name, "Set execute permissions or choose another command", apperrors.ExitCommandNotExecutable)
}

func validateExecutable(name string) error {
	if strings.ContainsRune(name, os.PathSeparator) || strings.Contains(name, "/") {
		err := checkExplicitPath(name)
		switch {
		case err == nil:
			return nil
		case stderrors.Is(err, os.ErrNotExist):
			return apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+name, "Check the command path", apperrors.ExitCommandNotFound)
		case stderrors.Is(err, syscall.EISDIR), runtime.GOOS != "windows" && stderrors.Is(err, os.ErrPermission):
			return notExecutable(name)
		default:
			return apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to inspect command", "Check command permissions", apperrors.ExitRuntimeError, err)
		}
	}
	if _, err := exec.LookPath(name); err != nil {
		if stderrors.Is(err, exec.ErrNotFound) && pathHasNonExecutable(name) {
			return notExecutable(name)
		}
		return apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+name, "Check the command name or PATH", apperrors.ExitCommandNotFound)
	}
	return nil
}
