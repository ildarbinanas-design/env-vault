# Spec Delta

## ADDED Requirements

### Requirement: Private backend smoke diagnostics

A match or an error in the smoke test's output scan SHALL fail the job.
Captured child streams SHALL NOT be printed on failure.

#### Scenario: Backend smoke output scan fails

- **WHEN** the scanner returns an error, even if every store operation passed
- **THEN** the job fails without printing any captured output

### Requirement: Verified E2E report upload

CI SHALL upload only the current platform and Go version's candidate report
directory after the runner confirms its completeness and final leak scan.
An interrupted run or failed scan SHALL withhold the artifact.

#### Scenario: Functional failure with complete diagnostics

- **WHEN** an E2E test fails but the final sanitized bundle passes validation
- **THEN** CI uploads only that verified directory and retains the test failure

#### Scenario: Final report check fails

- **WHEN** a sentinel remains or the runner cannot read a report
- **THEN** the job fails and uploads no reports

### Requirement: Archive checksum identity

Before publication and after download, each of the five checksum files SHALL
match the complete, freshly computed record for its own archive, with exactly
two spaces before the archive name and one trailing newline.

#### Scenario: Checksum names another archive

- **WHEN** the Windows sidecar contains a valid checksum line for a Linux archive
- **THEN** the check fails and blocks publication or the tap hand-off

### Requirement: Confirmed Homebrew branch and pull request

Only a successful lookup proving absence SHALL permit creation of a branch
or pull request. The workflow SHALL enable auto-merge only for one open
pull request from the expected tap branch to the tap's `main`, guarded by
the head commit checked for formula content and changed paths.

#### Scenario: Failed tap lookup

- **WHEN** a branch or pull request lookup fails or returns ambiguous data
- **THEN** the job stops before any further mutation

#### Scenario: Changed pull request head

- **WHEN** the head no longer matches the checked formula commit
- **THEN** the workflow refuses to enable auto-merge for that head
