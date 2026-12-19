# Spec Delta

## ADDED Requirements

### Requirement: Pass import destinations

Import SHALL apply fail and skip to existing filesystem aliases. If multiple
entries target the same pass file through case aliases, every conflict policy
SHALL reject the container with `BUNDLE_INVALID` before writing, including
during a dry run.

#### Scenario: Case-insensitive destination

- **WHEN** the destination treats `Probe` and `probe` as one file and a container includes both
- **THEN** import exits 5 without invoking pass to write either entry

#### Scenario: Case-sensitive destination

- **WHEN** the destination distinguishes `Probe` and `probe` and both are new
- **THEN** import preflight reports both as created
