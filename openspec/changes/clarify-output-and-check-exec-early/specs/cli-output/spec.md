# Spec Delta

## MODIFIED Requirements

### Requirement: Metadata output path protection

Before a command runs, env-vault SHALL refuse an `--output` path that is the
same file as the local config `.env-vault.yaml`, the `--config` path, the
user config path, the `.lock` file of any of them, the `export --out`
container or the `import` container, comparing file identity including
existing aliases. Such a conflict SHALL fail with `USAGE` before any other
action and without writing to that path. The check SHALL be repeated
immediately before publication. A newly discovered alias SHALL block the
metadata write and protect the file. The result SHALL follow the metadata
write failure rules, including the exception for a completed child.
A flag-parsing failure SHALL leave metadata files untouched.

#### Scenario: Output path is the config

- **WHEN** the user runs `env-vault --config c.yaml --output c.yaml profile show dev`
- **THEN** env-vault exits `2` with `USAGE` and message `Metadata output conflicts with a config or container path`, and `c.yaml` is unchanged

#### Scenario: An alias becomes visible after export

- **WHEN** an export creates a container and the filesystem now resolves the metadata path to that same file
- **THEN** the CLI leaves the container intact and reports its creation and the metadata failure with `RUNTIME_ERROR` and exit `1`
- **AND** a dry run SHALL NOT report creation of a container

### Requirement: Metadata write failure handling

For every command except a completed, non-dry-run `exec`, a failure to write
the `--output` file of a successful result SHALL fail the command with
`RUNTIME_ERROR` (exit `1`) and SHALL suppress the success output. In JSON and
JSONL the error envelope's `command` SHALL identify the completed subcommand.
In every mode the error SHALL state that the operation succeeded and metadata
publication failed, and direct the caller to check the output destination.
It SHALL NOT recommend repeating the operation or include the
underlying error in the envelope. The CLI SHALL preserve any completed
changes and SHALL NOT attempt a second publication to the failed destination.

A failure to write the file for an error result SHALL keep the original
error and exit code. In both cases, and only with `--verbose`, env-vault SHALL
write one `OUTPUT_WRITE_FAILED: <reason>` line to stderr. `--quiet` SHALL NOT
suppress it. The `exec` rules are in the `exec` specification.

#### Scenario: Output path is a directory

- **WHEN** the user runs `env-vault --verbose --output <existing directory> profile show dev`
- **THEN** stderr receives `OUTPUT_WRITE_FAILED: path is not a regular file`, then the `RUNTIME_ERROR` error lines, and env-vault exits `1`

#### Scenario: Config saved before a metadata failure

- **WHEN** `profile create` saves a new profile but its JSON metadata destination is a directory
- **THEN** the profile remains present and the CLI exits `1` with a single error envelope for `profile_create` explaining that only metadata publication failed

#### Scenario: Failed operation and unavailable metadata destination

- **WHEN** `secret check` reports a missing secret and the metadata file cannot be written
- **THEN** the caller receives `MISSING_SECRET` and exit `3` without any indication of success
