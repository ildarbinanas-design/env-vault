# Spec Delta

## MODIFIED Requirements

### Requirement: Command validation

After validating arguments, the selected profile and the combined mappings,
env-vault SHALL check the command before selecting a backend, looking up
secrets or checking inherited environment collisions. This order SHALL apply
to normal and dry runs. A command containing a path separator SHALL be checked
at that path. Otherwise env-vault SHALL look it up in `PATH`. A missing
command SHALL fail with `COMMAND_NOT_FOUND` (exit `127`). A directory or a
file without execute permission on Unix SHALL fail with
`COMMAND_NOT_EXECUTABLE` (exit `126`). Before launching a real child,
env-vault SHALL check the command again. A start failure for any other reason
SHALL fail with `RUNTIME_ERROR`.

#### Scenario: Unknown command

- **WHEN** the user runs `env-vault exec dev -- nope-cmd`
- **THEN** env-vault exits `127` with `COMMAND_NOT_FOUND` and message `Command not found: nope-cmd`

#### Scenario: Explicit Unix path without execute access

- **WHEN** the command path names a file the caller cannot execute even though another user can
- **THEN** both normal and dry-run invocations exit `126` with `COMMAND_NOT_EXECUTABLE`

#### Scenario: Missing executable and unavailable secret

- **WHEN** a valid mapping refers to a missing secret and the command does not exist
- **THEN** normal and dry runs exit `127` without opening a store or launching a child

#### Scenario: Duplicate target and missing executable

- **WHEN** a direct mapping duplicates a profile target and the command does not exist
- **THEN** env-vault exits `5` with `CONFIG_INVALID` before contacting the store

#### Scenario: Command disappears during secret resolution

- **WHEN** the executable disappears after the initial check and before a successful lookup returns
- **THEN** the launch check reports `COMMAND_NOT_FOUND` and no child runs
