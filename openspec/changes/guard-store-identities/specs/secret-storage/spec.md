# Spec Delta

## ADDED Requirements

### Requirement: Pass store readiness

For explicit and automatically selected pass, store operations SHALL reject
a missing directory or missing initialization with `BACKEND_UNAVAILABLE`.
A valid recipient configuration at the root or in the relevant subtree SHALL
be recognized without reading a secret or invoking pass for metadata.

#### Scenario: Missing store with pass installed

- **WHEN** pass is selected and its directory does not exist
- **THEN** secret list and import preflight fail with exit 4

#### Scenario: Nested initialization

- **WHEN** only the directory of a nested entry has a nonempty `.gpg-id`
- **THEN** checking that entry uses its metadata and listing its service works

### Requirement: Existing pass aliases

Existence checks SHALL recognize an existing encrypted pass file under an
equivalent filesystem spelling. Distinct filenames on a case-sensitive
filesystem SHALL remain distinct.

#### Scenario: Existing differently cased file

- **WHEN** `Probe.gpg` and `probe.gpg` name the same existing file
- **THEN** checking `probe` reports the existing record without decrypting it

#### Scenario: Equivalent Unicode service spelling

- **WHEN** NFC and NFD spellings of a service point to the same existing pass file
- **THEN** either spelling finds the record without renaming or decrypting it
