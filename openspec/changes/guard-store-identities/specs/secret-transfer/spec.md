# Spec Delta

## ADDED Requirements

### Requirement: Pass import destinations

Import SHALL apply fail and skip to existing filesystem aliases. If multiple
entries target the same pass file through case aliases or canonically
equivalent macOS service names, every conflict policy SHALL reject the
container with `BUNDLE_INVALID` before writing, including during a dry run.
The macOS Unicode check SHALL also apply on case-sensitive volumes. The
comparison SHALL preserve original names in storage and output.

#### Scenario: Case-insensitive destination

- **WHEN** the destination treats `Probe` and `probe` as one file and a container includes both
- **THEN** import exits 5 without invoking pass to write either entry

#### Scenario: Case-sensitive destination

- **WHEN** the destination distinguishes `Probe` and `probe` and both are new
- **THEN** import preflight reports both as created

#### Scenario: Composed and decomposed service names

- **WHEN** a bundle targets the same new secret under NFC and NFD spellings of `Équipe`
- **THEN** macOS pass import rejects the duplicate destination for all policies
- **AND** Linux pass import preserves both spellings on a filesystem that distinguishes them

## MODIFIED Requirements

### Requirement: Export selection

`export --out <path>` SHALL export every secret of the default service
`env-vault` plus every service named with `--with-services`, which accepts a
comma-separated list and may be repeated. Spaces immediately following an unquoted
comma are part of the list separator. Other surrounding
whitespace SHALL fail with `USAGE` instead of silently selecting a different
service. Repeated `--with-service` SHALL accept an exact literal name, even
with surrounding spaces or a comma. Windows Credential Manager SHALL
select each service once using
its native case-insensitive comparison. The first spelling in command-line
order wins across both flags, with the implicit default always first.
Other backends SHALL de-duplicate by exact name. An empty entry or invalid
service SHALL fail with `USAGE`. Services that are not named SHALL NOT
be exported, because a keychain cannot enumerate them. A missing `--out`
SHALL fail with `USAGE`. When the selection holds no secret, export SHALL
fail with `USAGE` and the message `No stored secrets to export`. A secret
deleted between listing and reading SHALL be skipped. The data SHALL contain
`path`, `services`, `secret_count`, `secrets` (each with `service`, `name`,
`record_id`, `fingerprint`), `kdf`, `cipher` and `dry_run`.

#### Scenario: Custom service

- **WHEN** secrets exist in `env-vault` and `team/ci` and the user runs `env-vault export --out vault.evb --with-services team/ci`
- **THEN** the container holds the secrets of both services and the data lists `services: ["env-vault","team/ci"]`

#### Scenario: Services differing by a trailing space

- **WHEN** both a padded and unpadded service exist
- **THEN** a padded single --with-services argument fails before opening a store
- **AND** --with-service selects the exact padded name for dry-run and export alongside the default service

#### Scenario: Windows service aliases

- **WHEN** a Windows export selects `ENV-VAULT`, `Team` and `TEAM` in that order
- **THEN** export and dry run report only `env-vault` and `Team` and list each once
- **AND** the container contains each selected physical record once
