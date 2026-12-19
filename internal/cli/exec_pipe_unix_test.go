//go:build unix

package cli

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore/teststore"
	"github.com/ildarbinanas-design/env-vault/internal/testutil"
)

func setupExecPipe(t *testing.T) {
	t.Helper()
	setupExecMetadata(t)
	store, err := teststore.NewFromEnv("exec")
	if err != nil || store.Set(t.Context(), secretstore.DefaultService, "test", []byte(testutil.EphemeralValue(t))) != nil {
		t.Fatal("cannot populate isolated test store")
	}
}

// Run against real standard descriptors so a SIGPIPE or a stalled reader is
// observable outside the process that owns the signal handlers.
func TestExecPipeHelper(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	if _, err := teststore.NewFromEnv("exec"); err != nil {
		os.Exit(91)
	}
	RunAndExit(os.Args[3:], os.Stdin, os.Stdout, os.Stderr)
}

func execPipeCommand(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestExecPipeHelper$", "--"}, args...)...)
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir(),
		teststore.BackendEnv + "=test", teststore.AllowEnv + "=1", teststore.StoreEnv + "=" + os.Getenv(teststore.StoreEnv),
	}
	return cmd
}

func TestExecClosedDiagnosticPipe(t *testing.T) {
	setupExecPipe(t)
	for _, tc := range []struct {
		name, script string
		code         int
		signal       syscall.Signal
	}{
		{"success", "exit 0", 0, 0},
		{"failure", "exit 7", 7, 0},
		{"masked", "exit 7", 7, 0},
		{"signal", "kill -TERM $$", -1, syscall.SIGTERM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read, write, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			read.Close()
			defer write.Close()
			args := []string{"--verbose", "--output", t.TempDir(), "exec"}
			if tc.name == "masked" {
				args = append(args, "--secret", "test:MASKED")
			}
			cmd := execPipeCommand(t, append(args, "--", "sh", "-c", tc.script)...)
			cmd.Stderr = write
			err = cmd.Run()
			if cmd.ProcessState == nil {
				t.Fatal(err)
			}
			status := cmd.ProcessState.Sys().(syscall.WaitStatus)
			if cmd.ProcessState.ExitCode() != tc.code || (tc.signal != 0 && status.Signal() != tc.signal) {
				t.Fatalf("closed stderr replaced child's result: %v", err)
			}
		})
	}
}
