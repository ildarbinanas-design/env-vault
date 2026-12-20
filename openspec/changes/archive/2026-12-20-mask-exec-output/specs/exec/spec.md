# Spec Delta

## MODIFIED Requirements

### Requirement: Invocation

`exec` SHALL be invoked as `exec [<profile>] [--secret <secret-name:ENV_NAME>
...] [--override-env] [--clean-env] [--no-mask] -- <command> [args...]`. A missing `--`
SHALL fail with `USAGE` and the message `Missing -- delimiter before child
command`. More than one argument before `--` SHALL fail with `USAGE`. An empty
command after `--` SHALL fail with `USAGE`. The child argv SHALL be executed
directly, without a shell; a shell runs only when the user names one, for
example `-- bash -lc '...'`.

#### Scenario: Missing delimiter

- **WHEN** the user runs `env-vault exec dev make test`
- **THEN** env-vault exits `2` with `USAGE` and does not read any secret

#### Scenario: Missing or empty first command argument

- **WHEN** `exec --secret tok:TOKEN --` has no command or the first argument after `--` is an empty string
- **THEN** env-vault exits `2` with `USAGE` before reading a profile or opening the store, including in dry-run mode

#### Scenario: Child flag

- **WHEN** a child argument after `--` is `--no-mask`
- **THEN** the child receives that argument and masking stays enabled

### Requirement: Standard streams

The child SHALL inherit stdin. By default, `exec` SHALL replace every exact
nonempty value injected during this invocation with `[REDACTED]`, matching
stdout and stderr independently. Overlapping matches SHALL form one redaction.
Matching SHALL include short values and binary data across write boundaries.
Other bytes SHALL pass through unchanged, including incomplete matches at EOF.
The filter SHALL NOT select inherited variables or skipped optional mappings.
It SHALL NOT require a second store read. On an interrupted read the filter SHALL
discard unresolved trailing bytes. A closed downstream pipe SHALL NOT
prevent reporting a nonzero child exit status.

For each injected value, matching SHALL include the original bytes and the
value visible to a child on Windows, plus these representations of each:

- standard and URL-safe Base64 with or without padding
- lowercase and uppercase hex with or without a 0x or 0X prefix
- URL query and path escaping and full percent encoding, using uppercase or
  lowercase escape digits while preserving the case of unescaped letters

Only contiguous matches on a single stream are covered. Other transformations,
partial values and data sent elsewhere can disclose secrets.

With `--no-mask` before `--`, or no nonempty injected values, the child
SHALL inherit the original output streams directly. Filtering may change
terminal detection and machine-readable data. env-vault SHALL NOT insert
diagnostics while the child runs. Child output can break machine-readable stdout.

#### Scenario: Child output passes through

- **WHEN** the child writes bytes unrelated to injected values to stdout and stderr
- **THEN** the same bytes appear on the corresponding streams

#### Scenario: Both streams with a failing child

- **WHEN** a child emits a value in several writes on stdout and again on stderr, then exits 7
- **THEN** each stream contains the replacement in place of that value and the exit code is 7

#### Scenario: Raw opt-out

- **WHEN** the user supplies `exec --no-mask` before the command delimiter
- **THEN** child stdout and stderr pass through byte for byte even if they contain injected values

#### Scenario: Encoded output

- **WHEN** a program writes the Base64, hex or URL forms of an injected value in multiple chunks
- **THEN** each supported form is masked, including padding, and unrelated text keeps its original case
