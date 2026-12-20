package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/ildarbinanas-design/env-vault/internal/atomicfile"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
)

type Options struct {
	JSON       bool
	JSONL      bool
	OutputPath string
	Quiet      bool
	Verbose    bool
	// ValidateOutputPath rechecks protected input identities immediately before
	// publishing metadata, including aliases of files created by the command.
	ValidateOutputPath func() error
	// A failed machine result can require a second metadata publication.
	// Share this guard across both renderers to warn once per invocation.
	MetadataWarningOnce *sync.Once
}

type ErrorObject struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
}

type Envelope struct {
	OK        bool         `json:"ok"`
	Command   string       `json:"command"`
	Timestamp string       `json:"timestamp"`
	Data      any          `json:"data"`
	Warnings  []string     `json:"warnings"`
	Error     *ErrorObject `json:"error"`
}

type Renderer struct {
	stdout  io.Writer
	stderr  io.Writer
	options Options
	now     func() time.Time
}

func New(stdout, stderr io.Writer, options Options) Renderer {
	return Renderer{
		stdout:  stdout,
		stderr:  stderr,
		options: options,
		now:     time.Now,
	}
}

// A publication failure is reported after the operation has already succeeded.
// Keep its cause for --verbose without publishing another envelope to that path.
type publicationFailure struct{ error }

func (e publicationFailure) Unwrap() error { return e.error }

func (r Renderer) Success(command string, data any, warnings []string) error {
	env := r.envelope(true, command, data, warnings, nil)
	if err := r.writeOutputFile(env); err != nil {
		message := "Operation succeeded but --output metadata could not be written"
		if dryRun, ok := boolFromData(data, "dry_run"); command == "export" && ok && !dryRun {
			message = "Encrypted container created but --output metadata could not be written"
		}
		return apperrors.Wrap(command, apperrors.CodeRuntimeError, message,
			"Check the --output path and permissions. Any changes already made remain in effect",
			apperrors.ExitRuntimeError, publicationFailure{err})
	}
	return r.writeSuccess(env)
}

// CommandSucceeded reports a completed child without turning a metadata-file
// failure into a failed command. Terminal output errors remain errors, as in
// Success; only the optional file failure is diagnosed through --verbose.
func (r Renderer) CommandSucceeded(command string, data any, warnings []string) error {
	env := r.envelope(true, command, data, warnings, nil)
	r.reportFileFailure(r.writeOutputFile(env))
	return r.writeSuccess(env)
}

func (r Renderer) reportFileFailure(err error) {
	if err == nil || !r.options.Verbose {
		return
	}
	warn := func() { fmt.Fprintf(r.stderr, "OUTPUT_WRITE_FAILED: %s\n", err.Error()) }
	if once := r.options.MetadataWarningOnce; once != nil {
		once.Do(warn)
		return
	}
	warn()
}

func (r Renderer) writeSuccess(env Envelope) error {
	if r.options.JSON || r.options.JSONL {
		return writeMachine(r.stdout, env, r.options.JSONL)
	}
	if r.options.Quiet {
		return nil
	}
	return r.writeHumanSuccess(env)
}

func (r Renderer) Error(command string, err *apperrors.AppError) error {
	return r.writeError(command, err, nil)
}

func (r Renderer) writeError(command string, err *apperrors.AppError, data any) error {
	if err == nil {
		err = apperrors.New(command, apperrors.CodeRuntimeError, "Unknown error", "Retry with --verbose or run env-vault doctor", apperrors.ExitRuntimeError)
	}
	if err.Command != "" {
		command = err.Command
	}
	obj := &ErrorObject{
		Code:        err.Code,
		Message:     err.Message,
		Remediation: err.Remediation,
	}
	env := r.envelope(false, command, data, nil, obj)
	if failure, ok := err.Cause.(publicationFailure); ok {
		r.reportFileFailure(failure.error)
	} else {
		r.reportFileFailure(r.writeOutputFile(env))
	}
	if r.options.JSON || r.options.JSONL {
		return writeMachine(r.stdout, env, r.options.JSONL)
	}
	if report, ok := data.(ProfileReport); ok {
		if err := report.writeHuman(r.stderr); err != nil {
			return err
		}
	}
	_, writeErr := fmt.Fprintf(r.stderr, "code=%s\nmessage=%s\nremediation=%s\n",
		env.Error.Code, env.Error.Message, env.Error.Remediation)
	return writeErr
}

// CommandFailed records in the --output file that the command exec ran exited
// with a non-zero status, or was killed by the named signal. It writes nothing
// to stdout or stderr: there a caller sees only the command's own output, and
// env-vault exits with its status. As for errors, a failure to write the file
// is reported only with --verbose.
func (r Renderer) CommandFailed(command string, data any, exitCode int, signalName string) {
	message := fmt.Sprintf("Command exited with status %d", exitCode)
	if signalName != "" {
		message = fmt.Sprintf("Command was killed by %s (status %d)", signalName, exitCode)
	}
	obj := &ErrorObject{
		Code:        apperrors.CodeCommandFailed,
		Message:     message,
		Remediation: "Inspect the command's output",
	}
	env := r.envelope(false, command, data, nil, obj)
	r.reportFileFailure(r.writeOutputFile(env))
}

func (r Renderer) envelope(ok bool, command string, data any, warnings []string, err *ErrorObject) Envelope {
	return Envelope{
		OK:        ok,
		Command:   command,
		Timestamp: r.now().UTC().Format(time.RFC3339),
		Data:      data,
		Warnings:  append([]string{}, warnings...),
		Error:     err,
	}
}

func writeMachine(w io.Writer, env Envelope, jsonl bool) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	if jsonl {
		return encoder.Encode(env)
	}
	return encoder.Encode(env)
}

func (r Renderer) writeHumanSuccess(env Envelope) error {
	switch env.Command {
	case "version":
		if line, ok := versionLine(env.Data); ok {
			_, err := fmt.Fprintln(r.stdout, line)
			return err
		}
	case "secret_set":
		name, _ := stringFromData(env.Data, "name")
		recordID, _ := stringFromData(env.Data, "record_id")
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintf(r.stdout, "dry run: secret %s would be stored (record: %s)\n", name, recordID)
			return err
		}
		action, _ := stringFromData(env.Data, "action")
		detail := "record: " + recordID
		if verified, ok := boolFromData(env.Data, "verified"); ok && verified {
			detail += ", verified"
		}
		_, err := fmt.Fprintf(r.stdout, "secret %s: %s (%s)\n", action, name, detail)
		return err
	case "secret_check":
		name, _ := stringFromData(env.Data, "name")
		recordID, _ := stringFromData(env.Data, "record_id")
		_, err := fmt.Fprintf(r.stdout, "secret exists: %s (record: %s)\n", name, recordID)
		return err
	case "secret_delete":
		name, _ := stringFromData(env.Data, "name")
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintf(r.stdout, "dry run: secret %s would be deleted\n", name)
			return err
		}
		_, err := fmt.Fprintf(r.stdout, "secret deleted: %s\n", name)
		return err
	case "secret_list":
		return writeSecretList(r.stdout, env.Data)
	case "profile_create":
		profile, _ := stringFromData(env.Data, "profile")
		path, _ := stringFromData(env.Data, "path")
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintf(r.stdout, "dry run: profile %s would be created (%s)\n", profile, path)
			return err
		}
		_, err := fmt.Fprintf(r.stdout, "profile created: %s (%s)\n", profile, path)
		return err
	case "profile_add":
		profile, _ := stringFromData(env.Data, "profile")
		envName, _ := stringFromData(env.Data, "env")
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintf(r.stdout, "dry run: profile %s would add %s\n", profile, envName)
			return err
		}
		_, err := fmt.Fprintf(r.stdout, "profile updated: %s added %s\n", profile, envName)
		return err
	case "profile_remove":
		profile, _ := stringFromData(env.Data, "profile")
		envName, _ := stringFromData(env.Data, "env")
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintf(r.stdout, "dry run: profile %s would remove %s\n", profile, envName)
			return err
		}
		_, err := fmt.Fprintf(r.stdout, "profile updated: %s removed %s\n", profile, envName)
		return err
	case "profile_show":
		return writeProfile(r.stdout, env.Data)
	case "exec":
		if dryRun, ok := boolFromData(env.Data, "dry_run"); ok && dryRun {
			_, err := fmt.Fprintln(r.stdout, "exec dry-run passed")
			return err
		}
		return nil
	case "doctor":
		if report, ok := env.Data.(ProfileReport); ok {
			return report.writeHuman(r.stdout)
		}
		return writeDoctor(r.stdout, env)
	case "import":
		if data, ok := env.Data.(map[string]any); ok && data["verify_only"] == true {
			_, err := fmt.Fprintf(r.stdout, "verified container version %d (records: %d)\n", data["version"], data["secret_count"])
			return err
		}
	}
	_, err := fmt.Fprintln(r.stdout, "ok")
	return err
}

// writeOutputFile publishes the envelope at the --output path atomically with
// mode 0600. It refuses a symlink or any other non-regular file there, as the
// config and transfer container writers do, instead of writing through it.
func (r Renderer) writeOutputFile(env Envelope) error {
	if r.options.OutputPath == "" {
		return nil
	}
	if r.options.ValidateOutputPath != nil {
		if err := r.options.ValidateOutputPath(); err != nil {
			return err
		}
	}
	var data bytes.Buffer
	if err := json.NewEncoder(&data).Encode(env); err != nil {
		return err
	}
	return atomicfile.Write(r.options.OutputPath, data.Bytes())
}

// versionLine renders the version, the short commit and the commit date on one
// line, for example "v0.4.0 (1fd6638, 2026-09-27)".
func versionLine(data any) (string, bool) {
	version, ok := stringFromData(data, "version")
	if !ok {
		return "", false
	}
	commit, _ := stringFromData(data, "commit")
	if commit == "" {
		return version, true
	}
	if len(commit) > 7 {
		commit = commit[:7]
	}
	commitTime, _ := stringFromData(data, "commit_time")
	if parsed, err := time.Parse(time.RFC3339, commitTime); err == nil {
		return fmt.Sprintf("%s (%s, %s)", version, commit, parsed.UTC().Format(time.DateOnly)), true
	}
	return fmt.Sprintf("%s (%s)", version, commit), true
}

func stringFromData(data any, key string) (string, bool) {
	m, ok := data.(map[string]any)
	if !ok {
		return "", false
	}
	value, ok := m[key].(string)
	return value, ok
}

func boolFromData(data any, key string) (bool, bool) {
	m, ok := data.(map[string]any)
	if !ok {
		return false, false
	}
	value, ok := m[key].(bool)
	return value, ok
}

func writeSecretList(w io.Writer, data any) error {
	m, ok := data.(map[string]any)
	if !ok {
		_, err := fmt.Fprintln(w, "no secrets")
		return err
	}
	items, _ := m["secrets"].([]map[string]string)
	if len(items) == 0 {
		_, err := fmt.Fprintln(w, "no secrets")
		return err
	}
	for _, item := range items {
		if _, err := fmt.Fprintf(w, "%s %s\n", item["name"], item["record_id"]); err != nil {
			return err
		}
	}
	return nil
}

func writeProfile(w io.Writer, data any) error {
	m, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	profile, _ := m["profile"].(string)
	if _, err := fmt.Fprintf(w, "profile: %s\n", profile); err != nil {
		return err
	}
	items, _ := m["secrets"].([]map[string]string)
	for _, item := range items {
		if _, err := fmt.Fprintf(w, "%s:%s required=%s\n", item["name"], item["env"], item["required"]); err != nil {
			return err
		}
	}
	return nil
}

func writeDoctor(w io.Writer, env Envelope) error {
	if _, err := fmt.Fprintln(w, "doctor: ok"); err != nil {
		return err
	}
	for _, warning := range env.Warnings {
		if _, err := fmt.Fprintf(w, "warning: %s\n", warning); err != nil {
			return err
		}
	}
	return nil
}
