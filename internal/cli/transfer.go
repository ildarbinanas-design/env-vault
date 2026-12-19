package cli

import (
	"bytes"
	"encoding/csv"
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/ildarbinanas-design/env-vault/internal/atomicfile"
	"github.com/ildarbinanas-design/env-vault/internal/bundle"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore/teststore"
)

// Conflict policies for import.
const (
	conflictFail      = "fail"
	conflictSkip      = "skip"
	conflictOverwrite = "overwrite"
)

// Reported per-secret outcomes.
const (
	actionCreated     = "created"
	actionOverwritten = "overwritten"
	actionSkipped     = "skipped"
)

// A transfer container carries secret values only. Profile mappings live in
// `.env-vault.yaml`, which holds no values and travels with the repository, so
// neither command reads or writes a config file.
func (a *App) exportCommand() *cobra.Command {
	var outPath string
	var force bool
	var selectors []serviceSelector
	cmd := &cobra.Command{
		Use:   "export --out <path>",
		Short: "Write stored secret values to an encrypted container",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if outPath == "" {
				return apperrors.Usage("export", "export requires --out", "Run: env-vault export --out <path>")
			}
			selected, err := exportServices("export", selectors)
			if err != nil {
				return err
			}

			dryRun := a.dryRun(cmd)
			// Refuse an unusable destination before the operator is asked to
			// type a passphrase twice.
			if !dryRun {
				if err := ensureExportTarget(outPath, force); err != nil {
					return err
				}
			}

			store, err := a.store("export")
			if err != nil {
				return err
			}
			if matcher, ok := store.(secretstore.ServiceMatcher); ok {
				selected, err = distinctServices(selected, matcher)
				if err != nil {
					return backendUnavailable("export", err)
				}
			}

			var payload bundle.Payload
			defer func() {
				for _, entry := range payload.Secrets {
					bundle.Wipe(entry.Value)
				}
			}()
			reported := make([]map[string]string, 0, 16)
			for _, service := range selected {
				items, err := store.List(cmd.Context(), service)
				if err != nil {
					return backendUnavailable("export", err)
				}
				sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
				for _, item := range items {
					if !dryRun {
						value, err := store.Get(cmd.Context(), service, item.Name)
						if stderrors.Is(err, secretstore.ErrNotFound) {
							// Deleted between the listing and the read.
							continue
						}
						if err != nil {
							return backendUnavailable("export", err)
						}
						payload.Secrets = append(payload.Secrets, bundle.SecretEntry{
							Service: service,
							Name:    item.Name,
							Value:   value,
						})
					}
					recordID := secretstore.RecordID(service, item.Name)
					reported = append(reported, map[string]string{
						"service":     service,
						"name":        item.Name,
						"record_id":   recordID,
						"fingerprint": recordID,
					})
				}
			}

			if len(reported) == 0 {
				return apperrors.Usage(
					"export",
					"No stored secrets to export",
					"Store a secret first, or name another service with --with-services",
				)
			}

			data := map[string]any{
				"path":         outPath,
				"services":     selected,
				"secret_count": len(reported),
				"secrets":      reported,
				"kdf":          bundle.KDFArgon2id,
				"cipher":       bundle.CipherAES256GCM,
				"dry_run":      dryRun,
			}
			if dryRun {
				return a.renderer().Success("export", data, nil)
			}

			passphrase, err := a.readPassphrase("export", true)
			if err != nil {
				return err
			}
			defer bundle.Wipe(passphrase)

			raw, err := bundle.Seal(payload, passphrase, bundle.Options{ToolVersion: currentBuild().Version})
			if err != nil {
				return bundleError("export", err)
			}
			write := atomicfile.WriteNew
			if force {
				write = atomicfile.Write
			}
			if err := write(outPath, raw); err != nil {
				return exportWriteError(err)
			}
			return a.renderer().Success("export", data, nil)
		},
	}
	cmd.Flags().StringVar(&outPath, "out", "", "container path to write")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite an existing container at --out")
	// Named --with-services rather than --service on purpose. On `secret set`,
	// --service replaces the default service; here the default is always
	// included and these are added to it. Reusing the name for the opposite
	// relationship would be a trap.
	// Preserve the first spelling even when the two flags are interleaved.
	cmd.Flags().Func("with-services", "additional `services`, comma-separated or repeated", func(value string) error {
		selectors = append(selectors, serviceSelector{value: value})
		return nil
	})
	cmd.Flags().Func("with-service", "one exact additional service `name`, repeatable (preserves commas and spaces)", func(value string) error {
		selectors = append(selectors, serviceSelector{value: value, literal: true})
		return nil
	})
	return cmd
}

func (a *App) importCommand() *cobra.Command {
	var onConflict string
	var verifyOnly bool
	cmd := &cobra.Command{
		Use:   "import <path>",
		Short: "Restore secret values from an encrypted container",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return apperrors.Usage("import", "import requires exactly one container path", "Run: env-vault import <path>")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			sourcePath := args[0]
			if verifyOnly && (a.dryRun(cmd) || cmd.Flags().Changed("on-conflict")) {
				return apperrors.Usage("import", "--verify-only cannot be combined with --dry-run or --on-conflict", "Use --verify-only for the file alone or --dry-run to check the destination")
			}
			policy, err := parseConflictPolicy(onConflict)
			if err != nil {
				return err
			}
			raw, err := readContainerFile("import", sourcePath)
			if err != nil {
				return err
			}

			passphrase, err := a.readPassphrase("import", false)
			if err != nil {
				return err
			}
			defer bundle.Wipe(passphrase)

			payload, err := bundle.Open(raw, passphrase)
			if err != nil {
				return bundleError("import", err)
			}
			defer func() {
				for _, entry := range payload.Secrets {
					bundle.Wipe(entry.Value)
				}
			}()
			if err := validateImportedPayload(payload); err != nil {
				return err
			}
			if verifyOnly {
				return a.renderer().Success("import", map[string]any{
					"verify_only": true, "version": bundle.Version, "secret_count": len(payload.Secrets),
				}, nil)
			}
			for _, entry := range payload.Secrets {
				if err := validateService(entry.Service); err != nil {
					return apperrors.Usage("import", "Container service "+entry.Service+": "+err.Error(), secretstore.PassServiceRemediation)
				}
			}

			store, err := a.store("import")
			if err != nil {
				return err
			}

			if validator, ok := store.(secretstore.IdentityValidator); ok {
				identities := make([]secretstore.Metadata, len(payload.Secrets))
				for i, entry := range payload.Secrets {
					identities[i] = secretstore.Metadata{Service: entry.Service, Name: entry.Name}
				}
				if err := validator.ValidateIdentities(identities); err != nil {
					if stderrors.Is(err, secretstore.ErrIdentityCollision) {
						return bundleError("import", fmt.Errorf("%w: %w", bundle.ErrInvalid, err))
					}
					return backendUnavailable("import", err)
				}
			}

			dryRun := a.dryRun(cmd)
			reported := make([]map[string]string, 0, len(payload.Secrets))
			writes := make([]bundle.SecretEntry, 0, len(payload.Secrets))
			services := map[string]struct{}{}

			for _, entry := range payload.Secrets {
				exists, err := store.Exists(cmd.Context(), entry.Service, entry.Name)
				if err != nil {
					return backendUnavailable("import", err)
				}
				action := actionCreated
				switch {
				case !exists:
					writes = append(writes, entry)
				case policy == conflictFail:
					return apperrors.SecretExists("import", entry.Name)
				case policy == conflictSkip:
					action = actionSkipped
				default:
					action = actionOverwritten
					writes = append(writes, entry)
				}
				services[entry.Service] = struct{}{}
				recordID := secretstore.RecordID(entry.Service, entry.Name)
				reported = append(reported, map[string]string{
					"service":     entry.Service,
					"name":        entry.Name,
					"record_id":   recordID,
					"fingerprint": recordID,
					"action":      action,
				})
			}

			data := map[string]any{
				"path":         sourcePath,
				"services":     sortedKeys(services),
				"secret_count": len(reported),
				"secrets":      reported,
				"on_conflict":  policy,
				"dry_run":      dryRun,
			}
			if err := refuseOversizedValues(store, writes); err != nil {
				return err
			}
			if dryRun {
				return a.renderer().Success("import", data, nil)
			}

			for _, entry := range writes {
				if err := store.Set(cmd.Context(), entry.Service, entry.Name, entry.Value); err != nil {
					if stderrors.Is(err, secretstore.ErrValueTooLarge) {
						return secretTooLarge("import", entry.Name, effectiveValueLimit(store))
					}
					return backendUnavailable("import", err)
				}
			}
			return a.renderer().Success("import", data, nil)
		},
	}
	cmd.Flags().StringVar(&onConflict, "on-conflict", conflictFail, "conflict policy: fail, skip, or overwrite")
	cmd.Flags().BoolVar(&verifyOnly, "verify-only", false, "authenticate and validate the container without accessing the destination")
	return cmd
}

type serviceSelector struct {
	value   string
	literal bool
}

func distinctServices(selected []string, matcher secretstore.ServiceMatcher) ([]string, error) {
	unique := selected[:0]
next:
	for _, service := range selected {
		for _, prior := range unique {
			equal, err := matcher.MatchService(prior, service)
			if err != nil {
				return nil, err
			}
			if equal {
				continue next
			}
		}
		unique = append(unique, service)
	}
	return unique, nil
}

// exportServices resolves the services to read. The default service is always
// included. Additional ones must be named explicitly, because a keychain
// offers no way to enumerate the services an application has used.
//
// Keep each flag occurrence distinct. A space after a list comma is a
// separator, while a space at the edge of a service can change its identity.
func exportServices(command string, selectors []serviceSelector) ([]string, error) {
	var extra []string
	for _, selection := range selectors {
		if selection.literal {
			extra = append(extra, selection.value)
			continue
		}
		list := selection.value
		reader := csv.NewReader(strings.NewReader(list))
		fields, err := reader.Read()
		if err != nil || strings.ContainsAny(list, "\r\n") {
			return nil, apperrors.Usage(command, "Invalid --with-services list", "Use --with-service once per exact service name")
		}
		for i, service := range fields {
			_, column := reader.FieldPos(i)
			if i > 0 && service != "" && list[column-1] == ' ' {
				service = strings.TrimLeft(service, " ")
			}
			if service != strings.TrimSpace(service) {
				return nil, apperrors.Usage(command, "Ambiguous whitespace in --with-services", "Use --with-service to preserve the exact service name")
			}
			extra = append(extra, service)
		}
	}
	selected := []string{secretstore.DefaultService}
	seen := map[string]struct{}{secretstore.DefaultService: {}}
	for _, service := range extra {
		if service == "" {
			return nil, apperrors.Usage(command, "Empty service name", "Remove the empty entry from the service list")
		}
		if err := validateService(service); err != nil {
			return nil, serviceUsage(command, err)
		}
		if _, duplicate := seen[service]; duplicate {
			continue
		}
		seen[service] = struct{}{}
		selected = append(selected, service)
	}
	return selected, nil
}

func sortedKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// readPassphrase collects the container passphrase.
//
// There is deliberately no flag or environment variable carrying a passphrase,
// mirroring the rule that a secret value never reaches the command line.
func (a *App) readPassphrase(command string, confirm bool) ([]byte, error) {
	// A partial gate must fail before stdin can become a passphrase source.
	// NewFromEnv validates the full gate without reading or creating a store file.
	if teststore.RequestedFromEnv() {
		if _, err := teststore.NewFromEnv(command); err != nil {
			return nil, err
		}
	}
	if a.passphraseReader == nil && !teststore.EnabledFromEnv() {
		return a.readTerminalPassphrase(command, confirm)
	}
	return a.collectPassphrase(command, confirm, a.passphraseInput(command))
}

func (a *App) collectPassphrase(command string, confirm bool, read func(string) ([]byte, error)) ([]byte, error) {
	first, err := read("Passphrase: ")
	if err != nil {
		return nil, err
	}
	if len(first) == 0 {
		return nil, apperrors.PassphraseInvalid(command, "Passphrase is empty", "Provide a non-empty passphrase")
	}
	if !confirm {
		return first, nil
	}

	if err := bundle.ValidatePassphrase(first); err != nil {
		bundle.Wipe(first)
		return nil, apperrors.PassphraseInvalid(
			command,
			capitalize(err.Error()),
			fmt.Sprintf("Use a passphrase of at least %d characters", bundle.MinPassphraseLength),
		)
	}
	second, err := read("Confirm passphrase: ")
	if err != nil {
		bundle.Wipe(first)
		return nil, err
	}
	defer bundle.Wipe(second)
	if !bytes.Equal(first, second) {
		bundle.Wipe(first)
		return nil, apperrors.PassphraseInvalid(command, "Passphrases do not match", "Retype the same passphrase at both prompts")
	}
	return first, nil
}

// passphraseInput selects where the passphrase comes from. Every source must
// return a freshly allocated slice on each call, because the caller wipes the
// confirmation independently of the passphrase it keeps.
func (a *App) passphraseInput(command string) func(prompt string) ([]byte, error) {
	if a.passphraseReader != nil {
		return a.passphraseReader
	}
	if teststore.EnabledFromEnv() {
		return a.gatedStdinPassphrase(command)
	}
	return a.terminalPassphrase(command)
}

func (a *App) terminalPassphrase(command string) func(string) ([]byte, error) {
	return a.terminalPassphraseWithReader(command, readHiddenPassword)
}

func (a *App) terminalPassphraseWithReader(command string, read func(int) ([]byte, error)) func(string) ([]byte, error) {
	return func(prompt string) ([]byte, error) {
		file, ok := a.stdin.(interface{ Fd() uintptr })
		if !ok || !term.IsTerminal(int(file.Fd())) {
			return nil, apperrors.Usage(command, "Interactive hidden prompt requires a terminal", "Run "+command+" from an interactive terminal")
		}
		fmt.Fprint(a.stderr, prompt)
		value, err := read(int(file.Fd()))
		fmt.Fprintln(a.stderr)
		if err != nil {
			return nil, apperrors.Wrap(command, apperrors.CodeRuntimeError, "Unable to read hidden passphrase prompt", "Retry from an interactive terminal", apperrors.ExitRuntimeError, err)
		}
		return value, nil
	}
}

// gatedStdinPassphrase reads the passphrase from stdin, and is reachable only
// when the complete insecure test-backend gate is already active. Under that
// gate every secret lives in a throwaway store, so this discloses nothing that
// the store itself does not. It exists so the black-box E2E suite, which runs
// the binary without a terminal, can still exercise a full round trip and scan
// the resulting container for leaked values.
func (a *App) gatedStdinPassphrase(command string) func(string) ([]byte, error) {
	var cached []byte
	var loaded bool
	return func(string) ([]byte, error) {
		if !loaded {
			value, err := io.ReadAll(a.stdin)
			if err != nil {
				return nil, apperrors.Wrap(command, apperrors.CodeRuntimeError, "Unable to read passphrase from stdin", "Provide the passphrase on stdin", apperrors.ExitRuntimeError, err)
			}
			if len(value) > 0 && value[len(value)-1] == '\n' {
				value = value[:len(value)-1]
			}
			if len(value) > 0 && value[len(value)-1] == '\r' {
				value = value[:len(value)-1]
			}
			cached, loaded = value, true
		}
		return append([]byte(nil), cached...), nil
	}
}

func parseConflictPolicy(value string) (string, error) {
	switch value {
	case conflictFail, conflictSkip, conflictOverwrite:
		return value, nil
	default:
		return "", apperrors.Usage("import", "Unsupported --on-conflict value: "+value, "Use --on-conflict fail, skip, or overwrite")
	}
}

// refuseOversizedValues checks all selected writes against common and backend
// limits before an import writes anything. Skipped entries are not writes.
func refuseOversizedValues(store secretstore.Store, entries []bundle.SecretEntry) error {
	limit := effectiveValueLimit(store)
	for _, entry := range entries {
		if len(entry.Value) > limit {
			return secretTooLarge("import", entry.Name, limit)
		}
	}
	return nil
}

func ensureExportTarget(path string, force bool) error {
	if err := atomicfile.ValidateTarget(path); err != nil {
		if atomicfile.IsUnsafeTarget(err) {
			return apperrors.Usage("export", "Unsafe container target: "+err.Error(), "Write the container to a regular file path")
		}
		return apperrors.Wrap("export", apperrors.CodeRuntimeError, "Unable to inspect the container target", "Check the --out path and permissions", apperrors.ExitRuntimeError, err)
	}
	if force {
		return nil
	}
	if _, err := os.Lstat(path); err == nil {
		return apperrors.Usage("export", "Container already exists: "+path, "Choose another --out path or pass --force")
	}
	return nil
}

func exportWriteError(err error) error {
	if stderrors.Is(err, os.ErrExist) {
		return apperrors.Usage("export", "Container already exists", "Choose another --out path or pass --force")
	}
	if atomicfile.IsUnsafeTarget(err) {
		return apperrors.Usage("export", "Unsafe container target: "+err.Error(), "Write the container to a regular file path")
	}
	return apperrors.Wrap("export", apperrors.CodeRuntimeError, "Unable to write the container", "Check the --out path and permissions", apperrors.ExitRuntimeError, err)
}

func readContainerFile(command, path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, apperrors.BundleInvalid(command, "Unable to read the container", "Check the container path and permissions", err)
	}
	if !info.Mode().IsRegular() {
		return nil, apperrors.BundleInvalid(command, "Container path is not a regular file", "Point import at a container file", nil)
	}
	if info.Size() > bundle.MaxContainerBytes {
		return nil, apperrors.BundleInvalid(command, "Container is too large", "Check that the file is an env-vault container", nil)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, apperrors.BundleInvalid(command, "Unable to read the container", "Check the container path and permissions", err)
	}
	return data, nil
}

// validateImportedPayload re-runs the ordinary name rules on decrypted
// contents. The container came from another machine, so its names are
// untrusted input even though the authentication tag verified.
func validateImportedPayload(payload bundle.Payload) error {
	for _, entry := range payload.Secrets {
		if err := secretstore.ValidateServiceName(entry.Service); err != nil {
			return apperrors.BundleInvalid("import", "Container has an invalid service name", "Re-export with a supported env-vault version", err)
		}
		if err := secretstore.ValidateSecretName(entry.Name); err != nil {
			return apperrors.BundleInvalid("import", "Container has an invalid secret name", "Re-export with a supported env-vault version", err)
		}
	}
	return nil
}

func bundleError(command string, err error) error {
	switch {
	case stderrors.Is(err, bundle.ErrAuthFailed):
		return apperrors.BundleAuthFailed(command, err)
	case stderrors.Is(err, bundle.ErrInvalid):
		return apperrors.BundleInvalid(command, containerDetail(err), "Check that the file is an env-vault container written by a compatible version", err)
	default:
		return apperrors.Wrap(command, apperrors.CodeRuntimeError, "Unable to process the container", "Retry with --verbose or run env-vault doctor", apperrors.ExitRuntimeError, err)
	}
}

func containerDetail(err error) string {
	detail := strings.TrimPrefix(err.Error(), bundle.ErrInvalid.Error()+": ")
	if detail == err.Error() {
		return "Invalid container"
	}
	return "Invalid container: " + detail
}

func capitalize(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
