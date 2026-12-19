package cli

import (
	"bytes"
	"context"
	"crypto/subtle"
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/ildarbinanas-design/env-vault/internal/bundle"
	"github.com/ildarbinanas-design/env-vault/internal/config"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/output"
	"github.com/ildarbinanas-design/env-vault/internal/runner"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	keyringstore "github.com/ildarbinanas-design/env-vault/internal/secretstore/keyring"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore/teststore"
)

type App struct {
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
	currentEnv    []string
	output        output.Options
	metadataReady bool
	metadataGuard func() error
	dryRunFlag    bool
	configPath    string
	// passphraseReader replaces the hidden container passphrase prompt in
	// tests. It is unexported and never assigned outside this package, so it
	// adds no flag, no environment variable, and no production code path.
	passphraseReader func(prompt string) ([]byte, error)
	// wrapStore wraps the secret store a command opened. Tests use it to give
	// the gated test backend a value limit; like passphraseReader, it is never
	// assigned outside this package.
	wrapStore func(secretstore.Store) secretstore.Store

	finishExecOutput func(time.Duration, <-chan os.Signal)
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	code, _ := newApp(stdin, stdout, stderr).runStatus(args)
	return code
}

// RunAndExit runs the command and exits the process. When exec's child was
// killed by a signal, env-vault ends with that same signal where possible.
func RunAndExit(args []string, stdin io.Reader, stdout, stderr io.Writer) {
	app := newApp(stdin, stdout, stderr)
	var diagnostics bytes.Buffer
	var terminal exitTerminal
	out, outFile := stdout.(*os.File)
	errOut, errFile := stderr.(*os.File)
	if outFile && errFile {
		app.finishExecOutput = func(remaining time.Duration, signals <-chan os.Signal) {
			// Keep SIGPIPE handled until process exit, including late writes.
			runner.HandleBrokenPipe()
			terminal = exitTerminal{remaining: remaining, signals: signals}
			terminal.selectStream(out)
			// A blocked optional warning must not consume the time needed
			// to deliver the machine-readable result on stdout.
			app.stdout, app.stderr = &terminal, &diagnostics
		}
	}
	code, sig := app.runStatus(args)
	if diagnostics.Len() != 0 {
		terminal.selectStream(errOut)
		_, _ = terminal.Write(diagnostics.Bytes())
	}
	if sig != nil {
		runner.ExitBySignal(sig)
	}
	os.Exit(code)
}

func newApp(stdin io.Reader, stdout, stderr io.Writer) *App {
	return &App{
		stdin:      stdin,
		stdout:     stdout,
		stderr:     stderr,
		currentEnv: os.Environ(),
	}
}

func (app *App) run(args []string) int {
	code, _ := app.runStatus(args)
	return code
}

func (app *App) runStatus(args []string) (int, os.Signal) {
	root := app.rootCommand()
	registerProfileCompletions(root, args)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		if !app.metadataReady {
			app.recoverErrorFormat(root, args)
		}
		if exitStatus, ok := apperrors.ExitStatusFrom(err); ok {
			return exitStatus.Code, exitStatus.Signal
		}
		appErr, ok := apperrors.From(err)
		if !ok {
			appErr = apperrors.Wrap("root", apperrors.CodeRuntimeError, "Unexpected runtime error", "Retry with --verbose or run env-vault doctor", apperrors.ExitRuntimeError, err)
		}
		_ = app.renderer().Error(appErr.Command, appErr)
		return appErr.ExitCode, nil
	}
	return apperrors.ExitSuccess, nil
}

func (a *App) rootCommand() *cobra.Command {
	var showVersion bool
	root := &cobra.Command{
		Use:           "env-vault",
		Short:         "OS-keychain-backed environment profile executor",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				return a.renderVersion()
			}
			return apperrors.Usage("root", "Command is required", "Run: env-vault --help")
		},
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if a.output.JSON && a.output.JSONL {
				return apperrors.Usage(commandID(cmd), "Use only one of --json or --jsonl", "Choose a single machine-readable output mode")
			}
			return nil
		},
	}
	root.SetOut(a.stdout)
	root.SetErr(a.stderr)
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return apperrors.Usage(commandID(cmd), err.Error(), "Run: "+cmd.CommandPath()+" --help")
	})

	flags := root.PersistentFlags()
	flags.BoolVar(&a.output.JSON, "json", false, "write env-vault messages as one JSON object")
	flags.BoolVar(&a.output.JSONL, "jsonl", false, "write env-vault messages as JSONL events")
	flags.StringVar(&a.output.OutputPath, "output", "", "write machine-readable env-vault metadata to a file")
	flags.BoolVar(&a.output.Quiet, "quiet", false, "suppress non-error human output")
	flags.BoolVar(&a.output.Verbose, "verbose", false, "include additional non-secret diagnostics")
	flags.BoolVar(&a.dryRunFlag, "dry-run", false, "validate without performing mutations or executing child processes")
	flags.StringVar(&a.configPath, "config", "", "config file path")
	root.Flags().BoolVar(&showVersion, "version", false, "print version and exit")

	root.AddCommand(a.versionCommand())
	root.AddCommand(a.secretCommand())
	root.AddCommand(a.profileCommand())
	root.AddCommand(a.execCommand())
	root.AddCommand(a.doctorCommand())
	root.AddCommand(a.exportCommand())
	root.AddCommand(a.importCommand())
	a.protectCommandArguments(root)
	return root
}

func (a *App) renderer() output.Renderer {
	options := a.output
	options.ValidateOutputPath = a.metadataGuard
	if !a.metadataReady {
		options.OutputPath = ""
	}
	return output.New(a.stdout, a.stderr, options)
}

func (a *App) dryRun(cmd *cobra.Command) bool {
	value, _ := cmd.Flags().GetBool("dry-run")
	if value {
		return true
	}
	value, _ = cmd.Root().PersistentFlags().GetBool("dry-run")
	return value
}

func (a *App) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.renderVersion()
		},
	}
}

func (a *App) renderVersion() error {
	return a.renderer().Success("version", currentBuild().data(), nil)
}

func (a *App) secretCommand() *cobra.Command {
	secretCmd := &cobra.Command{
		Use:   "secret",
		Short: "Manage secret metadata in the OS keychain",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return apperrors.Usage("secret", "Subcommand is required", "Run: env-vault secret --help")
		},
	}
	secretCmd.AddCommand(a.secretSetCommand())
	secretCmd.AddCommand(a.secretCheckCommand())
	secretCmd.AddCommand(a.secretDeleteCommand())
	secretCmd.AddCommand(a.secretListCommand())
	return secretCmd
}

func (a *App) secretSetCommand() *cobra.Command {
	var useStdin bool
	var verify bool
	var service string
	cmd := &cobra.Command{
		Use:   "set <name>",
		Short: "Store a secret without echoing it",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("secret_set", "secret set requires exactly one name", "Run: env-vault secret set <name>")
			}
			return wrapUsage("secret_set", config.ValidateSecretName(args[0]), "Use letters, digits, dot, underscore, dash, slash, or at-sign")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			service = defaultService(service)
			if err := validateService(service); err != nil {
				return serviceUsage("secret_set", err)
			}
			name := args[0]
			recordID := secretstore.RecordID(service, name)
			data := map[string]any{
				"name":        name,
				"service":     service,
				"record_id":   recordID,
				"fingerprint": recordID,
				"dry_run":     a.dryRun(cmd),
			}
			if a.dryRun(cmd) {
				// Store construction only validates selection and the test gate;
				// production backends open lazily on a store operation.
				if _, err := a.openStore("secret_set"); err != nil {
					return err
				}
				return a.renderer().Success("secret_set", data, nil)
			}
			value, err := a.readSecret(useStdin)
			if err != nil {
				return err
			}
			defer bundle.Wipe(value)
			store, err := a.store("secret_set")
			if err != nil {
				return err
			}
			limit := effectiveValueLimit(store)
			if len(value) > limit {
				return secretTooLarge("secret_set", "", limit)
			}
			ctx := context.Background()
			existed, err := store.Exists(ctx, service, name)
			if err != nil {
				return backendUnavailable("secret_set", err)
			}
			if err := store.Set(ctx, service, name, value); err != nil {
				if stderrors.Is(err, secretstore.ErrValueTooLarge) {
					return secretTooLarge("secret_set", "", limit)
				}
				return backendUnavailable("secret_set", err)
			}
			action := actionCreated
			if existed {
				action = actionOverwritten
			}
			data["action"] = action
			if verify {
				if err := verifyStoredSecret(ctx, store, service, name, value, action); err != nil {
					return err
				}
			}
			data["verified"] = verify
			return a.renderer().Success("secret_set", data, nil)
		},
	}
	cmd.Flags().BoolVar(&useStdin, "stdin", false, "read secret from a pipe or file on stdin (a terminal is refused) and trim exactly one trailing line ending (\\n or \\r\\n)")
	cmd.Flags().BoolVar(&verify, "verify", false, "read the stored value back and confirm it matches, without printing it")
	cmd.Flags().StringVar(&service, "service", secretstore.DefaultService, "keychain service name")
	return cmd
}

func (a *App) secretCheckCommand() *cobra.Command {
	var service string
	cmd := &cobra.Command{
		Use:   "check <name>",
		Short: "Check whether a secret exists",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("secret_check", "secret check requires exactly one name", "Run: env-vault secret check <name>")
			}
			return wrapUsage("secret_check", config.ValidateSecretName(args[0]), "Use a valid secret name")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			service = defaultService(service)
			if err := validateService(service); err != nil {
				return serviceUsage("secret_check", err)
			}
			store, err := a.store("secret_check")
			if err != nil {
				return err
			}
			exists, err := store.Exists(context.Background(), service, args[0])
			if err != nil {
				return backendUnavailable("secret_check", err)
			}
			if !exists {
				return missingSecretError("secret_check", service, args[0])
			}
			recordID := secretstore.RecordID(service, args[0])
			return a.renderer().Success("secret_check", map[string]any{
				"name":        args[0],
				"service":     service,
				"record_id":   recordID,
				"fingerprint": recordID,
			}, nil)
		},
	}
	cmd.Flags().StringVar(&service, "service", secretstore.DefaultService, "keychain service name")
	return cmd
}

func (a *App) secretDeleteCommand() *cobra.Command {
	var service string
	var confirm string
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a secret after explicit confirmation",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("secret_delete", "secret delete requires exactly one name", "Run: env-vault secret delete <name> --confirm <name>")
			}
			return wrapUsage("secret_delete", config.ValidateSecretName(args[0]), "Use a valid secret name")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			service = defaultService(service)
			if err := validateService(service); err != nil {
				return serviceUsage("secret_delete", err)
			}
			name := args[0]
			if confirm != name {
				return apperrors.New("secret_delete", apperrors.CodeConfirmationRequired, "Delete confirmation does not match secret name", "Re-run with --confirm "+name, apperrors.ExitUsage)
			}
			recordID := secretstore.RecordID(service, name)
			data := map[string]any{
				"name":        name,
				"service":     service,
				"record_id":   recordID,
				"fingerprint": recordID,
				"dry_run":     a.dryRun(cmd),
			}
			if a.dryRun(cmd) {
				return a.renderer().Success("secret_delete", data, nil)
			}
			store, err := a.store("secret_delete")
			if err != nil {
				return err
			}
			if err := store.Delete(context.Background(), service, name); stderrors.Is(err, secretstore.ErrNotFound) {
				return missingSecretError("secret_delete", service, name)
			} else if err != nil {
				return backendUnavailable("secret_delete", err)
			}
			return a.renderer().Success("secret_delete", data, nil)
		},
	}
	cmd.Flags().StringVar(&service, "service", secretstore.DefaultService, "keychain service name")
	cmd.Flags().StringVar(&confirm, "confirm", "", "required confirmation matching the secret name")
	return cmd
}

func (a *App) secretListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List secret names for the default service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := a.store("secret_list")
			if err != nil {
				return err
			}
			items, err := store.List(context.Background(), secretstore.DefaultService)
			if err != nil {
				return backendUnavailable("secret_list", err)
			}
			secrets := make([]map[string]string, 0, len(items))
			for _, item := range items {
				secrets = append(secrets, map[string]string{
					"name":        item.Name,
					"record_id":   item.RecordID,
					"fingerprint": item.RecordID,
				})
			}
			return a.renderer().Success("secret_list", map[string]any{"service": secretstore.DefaultService, "secrets": secrets}, nil)
		},
	}
}

func (a *App) profileCommand() *cobra.Command {
	profileCmd := &cobra.Command{
		Use:   "profile",
		Short: "Manage secret-to-env profile mappings",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return apperrors.Usage("profile", "Subcommand is required", "Run: env-vault profile --help")
		},
	}
	profileCmd.AddCommand(a.profileCreateCommand())
	profileCmd.AddCommand(a.profileAddCommand())
	profileCmd.AddCommand(a.profileRemoveCommand())
	profileCmd.AddCommand(a.profileShowCommand())
	return profileCmd
}

func (a *App) profileCreateCommand() *cobra.Command {
	var local bool
	var global bool
	cmd := &cobra.Command{
		Use:   "create <profile>",
		Short: "Create a profile mapping file entry",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("profile_create", "profile create requires exactly one profile name", "Run: env-vault profile create <profile>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := config.ResolveCreatePath(a.configPath, local, global)
			if err != nil {
				return err
			}
			profile := args[0]
			dryRun := a.dryRun(cmd)
			if err := applyConfigMutation(cmd.Context(), path, dryRun, func(cfg *config.File) (bool, error) {
				if _, exists := cfg.Profiles[profile]; exists {
					return false, apperrors.New("profile_create", apperrors.CodeProfileExists, "Profile already exists: "+profile, "Choose another profile or update the existing one", apperrors.ExitUsage)
				}
				cfg.Profiles[profile] = config.Profile{}
				return true, nil
			}); err != nil {
				return err
			}
			data := map[string]any{"profile": profile, "path": path, "dry_run": dryRun}
			return a.renderer().Success("profile_create", data, nil)
		},
	}
	cmd.Flags().BoolVar(&local, "local", false, "write .env-vault.yaml in the current directory")
	cmd.Flags().BoolVar(&global, "global", false, "write the user config")
	return cmd
}

func (a *App) profileAddCommand() *cobra.Command {
	var checkSecret bool
	cmd := &cobra.Command{
		Use:   "add <profile> <secret-name:ENV_NAME>",
		Short: "Add a secret mapping to a profile",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return apperrors.Usage("profile_add", "profile add requires a profile and mapping", "Run: env-vault profile add <profile> <secret-name:ENV_NAME>")
			}
			_, err := config.ParseMapping(args[1])
			return wrapUsage("profile_add", err, "Use <secret-name>:<ENV_NAME>")
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			mapping, _ := config.ParseMapping(args[1])
			if checkSecret {
				store, err := a.store("profile_add")
				if err != nil {
					return err
				}
				exists, err := store.Exists(cmd.Context(), secretstore.DefaultService, mapping.Name)
				if err != nil {
					return backendUnavailable("profile_add", err)
				}
				if !exists {
					return missingSecretError("profile_add", secretstore.DefaultService, mapping.Name)
				}
			}
			path, _, err := config.ResolveReadPath(a.configPath)
			if err != nil {
				return err
			}
			profileName := args[0]
			dryRun := a.dryRun(cmd)
			if err := applyConfigMutation(cmd.Context(), path, dryRun, func(cfg *config.File) (bool, error) {
				profile, ok := cfg.Profiles[profileName]
				if !ok {
					return false, apperrors.New("profile_add", apperrors.CodeProfileNotFound, "Profile not found: "+profileName, "Run: env-vault profile create "+profileName, apperrors.ExitUsage)
				}
				for _, existing := range profile.Secrets {
					if strings.EqualFold(existing.Env, mapping.Env) {
						if existing.Env == mapping.Env && existing.Name == mapping.Name {
							return false, nil
						}
						return false, apperrors.ConfigInvalid("profile_add", "Target env var is already mapped: "+existing.Env, "Remove the old mapping before adding a new one", nil)
					}
				}
				profile.Secrets = append(profile.Secrets, mapping)
				cfg.Profiles[profileName] = profile
				return true, nil
			}); err != nil {
				return err
			}
			data := map[string]any{"profile": profileName, "name": mapping.Name, "env": mapping.Env, "path": path, "dry_run": dryRun}
			return a.renderer().Success("profile_add", data, nil)
		},
	}
	cmd.Flags().BoolVar(&checkSecret, "check-secret", false, "verify that the mapped secret already exists")
	return cmd
}

func (a *App) profileRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <profile> <ENV_NAME|secret-name:ENV_NAME>",
		Short: "Remove a secret mapping from a profile",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return apperrors.Usage("profile_remove", "profile remove requires a profile and selector", "Run: env-vault profile remove <profile> <ENV_NAME|secret-name:ENV_NAME>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			path, _, err := config.ResolveReadPath(a.configPath)
			if err != nil {
				return err
			}
			profileName := args[0]
			dryRun := a.dryRun(cmd)
			var removedEnv string
			if err := applyConfigMutation(cmd.Context(), path, dryRun, func(cfg *config.File) (bool, error) {
				profile, ok := cfg.Profiles[profileName]
				if !ok {
					return false, apperrors.New("profile_remove", apperrors.CodeProfileNotFound, "Profile not found: "+profileName, "Run: env-vault profile create "+profileName, apperrors.ExitUsage)
				}
				updated, removedMappingEnv, removed, err := config.RemoveMapping(profile, args[1])
				if err != nil {
					return false, apperrors.Usage("profile_remove", err.Error(), "Use ENV_NAME or <secret-name>:<ENV_NAME>")
				}
				if !removed {
					return false, apperrors.New("profile_remove", apperrors.CodeConfigInvalid, "Mapping not found: "+args[1], "Run: env-vault profile show "+profileName, apperrors.ExitConfigInvalid)
				}
				removedEnv = removedMappingEnv
				cfg.Profiles[profileName] = updated
				return true, nil
			}); err != nil {
				return err
			}
			data := map[string]any{"profile": profileName, "env": removedEnv, "path": path, "dry_run": dryRun}
			return a.renderer().Success("profile_remove", data, nil)
		},
	}
	return cmd
}

func (a *App) profileShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <profile>",
		Short: "Show profile mappings without secret values",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("profile_show", "profile show requires exactly one profile name", "Run: env-vault profile show <profile>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, path, _, err := config.LoadForRead(a.configPath)
			if err != nil {
				return err
			}
			profileName := args[0]
			profile, ok := cfg.Profiles[profileName]
			if !ok {
				return apperrors.New("profile_show", apperrors.CodeProfileNotFound, "Profile not found: "+profileName, "Run: env-vault profile create "+profileName, apperrors.ExitUsage)
			}
			secrets := make([]map[string]string, 0, len(profile.Secrets))
			for _, mapping := range profile.Secrets {
				required := "false"
				if mapping.Required {
					required = "true"
				}
				secrets = append(secrets, map[string]string{
					"name":     mapping.Name,
					"env":      mapping.Env,
					"required": required,
				})
			}
			return a.renderer().Success("profile_show", map[string]any{
				"profile": profileName,
				"path":    path,
				"secrets": secrets,
			}, nil)
		},
	}
}

func (a *App) execCommand() *cobra.Command {
	var directSpecs []string
	var overrideEnv bool
	var cleanEnv bool
	var noMask bool
	cmd := &cobra.Command{
		Use:   "exec [<profile>] [--secret <secret-name:ENV_NAME> ...] [--override-env] [--clean-env] [--no-mask] -- <cmd> [args...]",
		Short: "Execute a command with secrets injected through environment variables",
		Long:  "Mask injected values and common Base64, hex and URL forms in child stdout and stderr by default.\nUse --no-mask only with trusted commands that require raw bytes or a terminal.",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dash := cmd.ArgsLenAtDash()
			if dash < 0 {
				return apperrors.Usage("exec", "Missing -- delimiter before child command", "Run: env-vault exec [profile] -- <cmd> [args...]")
			}
			if dash > 1 {
				return apperrors.Usage("exec", "exec accepts at most one profile before --", "Run: env-vault exec [profile] -- <cmd> [args...]")
			}
			argv := args[dash:]
			if err := runner.ValidateArgv(argv); err != nil {
				return err
			}
			commandRunner := runner.CommandRunner{
				Stdin: a.stdin, Stdout: a.stdout, Stderr: a.stderr,
				FinishOutput: a.finishExecOutput,
			}
			var profileMappings []config.SecretMapping
			if dash == 1 {
				cfg, _, _, err := config.LoadForRead(a.configPath)
				if err != nil {
					return err
				}
				profile, ok := cfg.Profiles[args[0]]
				if !ok {
					return apperrors.New("exec", apperrors.CodeProfileNotFound, "Profile not found: "+args[0], "Run: env-vault profile create "+args[0], apperrors.ExitUsage)
				}
				profileMappings = profile.Secrets
			}
			directMappings := make([]config.SecretMapping, 0, len(directSpecs))
			for _, spec := range directSpecs {
				mapping, err := config.ParseMapping(spec)
				if err != nil {
					return apperrors.Usage("exec", err.Error(), "Use --secret <secret-name>:<ENV_NAME>")
				}
				directMappings = append(directMappings, mapping)
			}
			store, err := a.store("exec")
			if err != nil {
				return err
			}
			resolved, err := runner.Resolve(context.Background(), store, profileMappings, directMappings, runner.ResolveOptions{
				Command:     "exec",
				Service:     secretstore.DefaultService,
				OverrideEnv: overrideEnv,
				CleanEnv:    cleanEnv,
				DryRun:      a.dryRun(cmd),
				CurrentEnv:  a.currentEnv,
			})
			if err != nil {
				return err
			}
			if err := commandRunner.Validate(argv); err != nil {
				return err
			}
			data := execData(argv, resolved, overrideEnv, cleanEnv, a.dryRun(cmd))
			if a.dryRun(cmd) {
				return a.renderer().Success("exec", data, nil)
			}
			exitCode, err := commandRunner.RunResolved(context.Background(), argv, resolved, noMask)
			if a.output.Verbose && a.output.OutputPath != "" {
				a.output.MetadataWarningOnce = new(sync.Once)
				// The optional metadata diagnostic must never replace a child
				// result with SIGPIPE, even when output was passed through.
				stopPipe := runner.HandleBrokenPipe()
				defer stopPipe()
			}
			if status, ok := apperrors.ExitStatusFrom(err); ok {
				// The command was killed by a signal.
				data["exit_code"] = status.Code
				signalName := ""
				if status.Signal != nil {
					signalName = runner.SignalName(status.Signal)
					data["signal"] = signalName
				}
				a.renderer().CommandFailed("exec", data, status.Code, signalName)
				return err
			}
			if err != nil {
				return err
			}
			if exitCode != 0 {
				data["exit_code"] = exitCode
				a.renderer().CommandFailed("exec", data, exitCode, "")
				return apperrors.NewExitStatus(exitCode)
			}
			if err := a.renderer().CommandSucceeded("exec", data, nil); err != nil {
				return apperrors.Wrap("exec", apperrors.CodeRuntimeError, "Unable to write command result", "Check the output reader before running another command", apperrors.ExitRuntimeError, err)
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&directSpecs, "secret", nil, "direct secret mapping <secret-name:ENV_NAME>")
	cmd.Flags().BoolVar(&overrideEnv, "override-env", false, "allow secrets to override existing env vars")
	cmd.Flags().BoolVar(&cleanEnv, "clean-env", false, "start the child with a minimal environment")
	cmd.Flags().BoolVar(&noMask, "no-mask", false, "pass child output through unchanged (may expose injected secrets)")
	return cmd
}

func (a *App) doctorCommand() *cobra.Command {
	var profile string
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check non-secret env-vault configuration and backend status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("profile") && profile == "" {
				return apperrors.Usage("doctor", "Profile name is empty", "Run: env-vault doctor --profile <name>")
			}
			cfg, cfgPath, cfgExists, cfgErr := config.LoadForRead(a.configPath)
			warnings := []string{}
			if cfgErr != nil {
				if appErr, ok := apperrors.From(cfgErr); ok {
					return appErr
				}
				return cfgErr
			}
			backend := "keyring"
			if teststore.EnabledFromEnv() {
				backend = "test"
			} else if os.Getenv(teststore.BackendEnv) == "pass" {
				backend = "pass"
			}
			if profile != "" {
				selected, ok := cfg.Profiles[profile]
				if !ok {
					return apperrors.New("doctor", apperrors.CodeProfileNotFound, "Profile not found: "+profile, "Check the profile name and selected config", apperrors.ExitUsage)
				}
				return a.doctorProfile(cmd.Context(), cfgPath, profile, backend, selected.Secrets)
			}
			store, err := a.store("doctor")
			if err != nil {
				warnings = append(warnings, err.Error())
			} else if _, err := store.List(context.Background(), secretstore.DefaultService); err != nil {
				warnings = append(warnings, "secret backend unavailable")
			}
			return a.renderer().Success("doctor", map[string]any{
				"config_path":   cfgPath,
				"config_exists": cfgExists,
				"backend":       backend,
				"test_backend":  teststore.EnabledFromEnv(),
			}, warnings)
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "", "check a profile against backend metadata and the inherited environment")
	return cmd
}

func (a *App) store(command string) (secretstore.Store, error) {
	store, err := a.openStore(command)
	if err != nil || a.wrapStore == nil {
		return store, err
	}
	return a.wrapStore(store), nil
}

func (a *App) openStore(command string) (secretstore.Store, error) {
	if teststore.EnabledFromEnv() {
		return teststore.NewFromEnv(command)
	}
	if teststore.RequestedFromEnv() {
		return teststore.NewFromEnv(command)
	}
	switch os.Getenv(teststore.BackendEnv) {
	case "", "keyring":
		return keyringstore.New(), nil
	case "pass":
		return keyringstore.NewPass(), nil
	default:
		return nil, apperrors.BackendUnavailable(command, "Unsupported secret backend requested", "Use an allowed production keyring backend or the explicitly gated test backend", secretstore.ErrUnavailable)
	}
}

// trimLineEnding removes exactly one trailing line ending, "\n" or "\r\n".
// Windows shells terminate piped lines with "\r\n"; keeping the "\r" would
// store a value that differs from the one the user meant.
func trimLineEnding(value []byte) []byte {
	if len(value) > 0 && value[len(value)-1] == '\n' {
		value = value[:len(value)-1]
		if len(value) > 0 && value[len(value)-1] == '\r' {
			value = value[:len(value)-1]
		}
	}
	return value
}

func (a *App) readSecret(useStdin bool) ([]byte, error) {
	if useStdin {
		// A terminal would echo the value while the user types it, so --stdin
		// takes only a pipe or a file.
		if file, ok := a.stdin.(interface{ Fd() uintptr }); ok && term.IsTerminal(int(file.Fd())) {
			return nil, apperrors.Usage("secret_set", "--stdin reads a pipe, but stdin is a terminal that would show the secret", "Omit --stdin to type the secret at the hidden prompt, or pipe it into --stdin")
		}
		owned, err := io.ReadAll(io.LimitReader(a.stdin, int64(secretstore.MaxValueBytes+3)))
		if err != nil {
			bundle.Wipe(owned)
			return nil, apperrors.Wrap("secret_set", apperrors.CodeRuntimeError, "Unable to read secret from stdin", "Retry with --stdin and a readable pipe", apperrors.ExitRuntimeError, err)
		}
		value := trimLineEnding(owned)
		// The returned slice no longer owns the trimmed suffix. Wipe that
		// suffix now; the command wipes the retained value after using it.
		bundle.Wipe(owned[len(value):])
		if len(value) > secretstore.MaxValueBytes {
			bundle.Wipe(owned)
			return nil, secretTooLarge("secret_set", "", secretstore.MaxValueBytes)
		}
		if len(value) == 0 {
			return nil, apperrors.Usage("secret_set", "Secret input is empty", "Provide secret input through a hidden prompt or --stdin")
		}
		return value, nil
	}
	file, ok := a.stdin.(interface{ Fd() uintptr })
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return nil, apperrors.Usage("secret_set", "Interactive hidden prompt requires a terminal", "Use --stdin when piping secret input")
	}
	fmt.Fprint(a.stderr, "Secret: ")
	value, err := readHiddenSecret(int(file.Fd()))
	fmt.Fprintln(a.stderr)
	if err != nil {
		bundle.Wipe(value)
		if stderrors.Is(err, secretstore.ErrValueTooLarge) {
			return nil, secretTooLarge("secret_set", "", secretstore.MaxValueBytes)
		}
		return nil, apperrors.Wrap("secret_set", apperrors.CodeRuntimeError, "Unable to read hidden secret prompt", "Retry from an interactive terminal or use --stdin", apperrors.ExitRuntimeError, err)
	}
	if len(value) == 0 {
		return nil, apperrors.Usage("secret_set", "Secret input is empty", "Provide a non-empty secret")
	}
	return value, nil
}

func execData(argv []string, resolved runner.ResolveResult, overrideEnv, cleanEnv, dryRun bool) map[string]any {
	secrets := make([]map[string]string, 0, len(resolved.Secrets))
	for _, item := range resolved.Secrets {
		secrets = append(secrets, map[string]string{
			"name":        item.Name,
			"env":         item.Env,
			"record_id":   item.RecordID,
			"fingerprint": item.RecordID,
		})
	}
	return map[string]any{
		"argv":         append([]string{}, argv...),
		"secret_count": len(secrets),
		"secrets":      secrets,
		"override_env": overrideEnv,
		"clean_env":    cleanEnv,
		"dry_run":      dryRun,
	}
}

func commandID(cmd *cobra.Command) string {
	if cmd == nil {
		return "root"
	}
	switch cmd.Name() {
	case "version":
		return "version"
	case "set":
		return "secret_set"
	case "check":
		return "secret_check"
	case "delete":
		return "secret_delete"
	case "list":
		return "secret_list"
	case "create":
		return "profile_create"
	case "add":
		return "profile_add"
	case "remove":
		return "profile_remove"
	case "show":
		return "profile_show"
	case "exec":
		return "exec"
	case "doctor":
		return "doctor"
	case "export":
		return "export"
	case "import":
		return "import"
	default:
		return cmd.Name()
	}
}

func wrapUsage(command string, err error, remediation string) error {
	if err == nil {
		return nil
	}
	return apperrors.Usage(command, err.Error(), remediation)
}

func defaultService(service string) string {
	if service == "" {
		return secretstore.DefaultService
	}
	return service
}

func validateService(service string) error {
	if err := secretstore.ValidateServiceName(service); err != nil {
		return err
	}
	if os.Getenv(teststore.BackendEnv) == "pass" {
		return secretstore.ValidatePassServiceName(service)
	}
	return nil
}

// serviceUsage reports an invalid service name as a usage error.
func serviceUsage(command string, err error) *apperrors.AppError {
	remediation := "Use a safe relative slash-separated service name"
	if stderrors.Is(err, secretstore.ErrPassServiceSlash) {
		remediation = secretstore.PassServiceRemediation
	}
	return apperrors.Usage(command, err.Error(), remediation)
}

func missingSecretError(command, service, name string) *apperrors.AppError {
	remediation := "Run: env-vault secret set " + name
	if service != secretstore.DefaultService {
		remediation += " --service " + service
	}
	return apperrors.New(command, apperrors.CodeMissingSecret, "Missing secret: "+name, remediation, apperrors.ExitMissingSecret)
}

func backendUnavailable(command string, err error) *apperrors.AppError {
	return apperrors.BackendUnavailable(command, "Secret backend unavailable", secretstore.BackendRemediation(err), err)
}

// verifyStoredSecret reads after the backend reports a successful write and
// compares in constant time without printing or digesting the value. A failed
// check leaves persistence unconfirmed and does not roll back the write. action
// comes from the existence check before the write. The read-back copy is cleared.
func verifyStoredSecret(ctx context.Context, store secretstore.Store, service, name string, want []byte, action string) error {
	got, err := store.Get(ctx, service, name)
	defer clear(got)
	if stderrors.Is(err, secretstore.ErrNotFound) {
		return apperrors.SecretUnverified("secret_set", name, action)
	}
	if err != nil {
		return apperrors.BackendUnavailable("secret_set", "Backend reported success for secret "+name+" (action: "+action+"), but reading it back failed", secretstore.BackendRemediation(err), err)
	}
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return apperrors.SecretUnverified("secret_set", name, action)
	}
	return nil
}

func applyConfigMutation(ctx context.Context, path string, dryRun bool, mutate config.TransactionFunc) error {
	if !dryRun {
		return config.Transaction(ctx, path, mutate)
	}
	if err := config.ValidateTarget(path); err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	_, err = mutate(cfg)
	if err != nil {
		return err
	}
	if err := config.Validate(cfg); err != nil {
		return apperrors.ConfigInvalid("config", "Invalid config transaction", "Fix profile mappings before saving", err)
	}
	return nil
}
