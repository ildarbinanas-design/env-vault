package runner

import (
	"context"
	stderrors "errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/platform"
)

type CommandRunner struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func (r CommandRunner) Validate(argv []string) error {
	if len(argv) == 0 {
		return apperrors.Usage("exec", "Command is missing after --", "Run: env-vault exec [profile] -- <cmd> [args...]")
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
	targets := make(map[string]bool, len(resolved.Secrets))
	for _, s := range resolved.Secrets {
		targets[s.Env] = true
	}
	seen := make(map[string]bool)
	var patterns []pattern
	for _, entry := range resolved.Env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && targets[key] && value != "" && !seen[value] {
			seen[value] = true
			patterns = append(patterns, compilePattern(value))
		}
	}
	return r.run(ctx, argv, resolved.Env, patterns)
}

// Separate filters create two copy goroutines even when both streams go to
// the same writer. Preserve os/exec's serialization for a shared destination.
type sharedWriter struct {
	mu  sync.Mutex
	dst io.Writer
}

func (s *sharedWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dst.Write(p)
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
	var filters []*maskWriter
	if len(patterns) != 0 {
		if r.Stdout != nil && reflect.ValueOf(r.Stdout).Comparable() && r.Stdout == r.Stderr {
			shared := &sharedWriter{dst: r.Stdout}
			cmd.Stdout, cmd.Stderr = shared, shared
		}
		for _, dst := range []*io.Writer{&cmd.Stdout, &cmd.Stderr} {
			if *dst != nil {
				w := newMaskWriter(*dst, patterns)
				filters = append(filters, w)
				*dst = w
			}
		}
		// A background descendant can keep the new pipes open after the
		// direct child has exited. Bound that wait, not the child's runtime.
		cmd.WaitDelay = 5 * time.Second
	}
	// Subscribe before Start so a fast child cannot become ready while the
	// parent still has the default signal disposition.
	signals := signalNotifications()
	if err := cmd.Start(); err != nil {
		stopSignalNotifications(signals)
		if stderrors.Is(err, exec.ErrNotFound) {
			return apperrors.ExitCommandNotFound, apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+argv[0], "Check the command name or PATH", apperrors.ExitCommandNotFound)
		}
		remediation := "Check command permissions and arguments"
		if stderrors.Is(err, syscall.E2BIG) {
			remediation = "The environment exceeds the operating system limit; reduce the size or number of secrets"
		}
		return apperrors.ExitRuntimeError, apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to start command", remediation, apperrors.ExitRuntimeError, err)
	}
	stop := forwardSignals(cmd.Process, signals)
	defer stop()
	err := cmd.Wait()
	for _, filter := range filters {
		if flushErr := filter.finish(); err == nil {
			err = flushErr
		}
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

func validateExecutable(name string) error {
	if strings.ContainsRune(name, os.PathSeparator) || strings.Contains(name, "/") {
		info, err := os.Stat(name)
		if os.IsNotExist(err) {
			return apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+name, "Check the command path", apperrors.ExitCommandNotFound)
		}
		if err != nil {
			return apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to inspect command", "Check command permissions", apperrors.ExitRuntimeError, err)
		}
		if info.IsDir() || !platform.IsExecutable(info.Mode()) {
			return apperrors.New("exec", apperrors.CodeCommandNotExecutable, "Command is not executable: "+name, "Set execute permissions or choose another command", apperrors.ExitCommandNotExecutable)
		}
		return nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		if stderrors.Is(err, exec.ErrNotFound) && pathHasNonExecutable(name) {
			return apperrors.New("exec", apperrors.CodeCommandNotExecutable, "Command is not executable: "+name, "Set execute permissions or choose another command", apperrors.ExitCommandNotExecutable)
		}
		return apperrors.New("exec", apperrors.CodeCommandNotFound, "Command not found: "+name, "Check the command name or PATH", apperrors.ExitCommandNotFound)
	}
	info, err := os.Stat(filepath.Clean(path))
	if err == nil && (info.IsDir() || !platform.IsExecutable(info.Mode())) {
		return apperrors.New("exec", apperrors.CodeCommandNotExecutable, "Command is not executable: "+name, "Set execute permissions or choose another command", apperrors.ExitCommandNotExecutable)
	}
	return nil
}
