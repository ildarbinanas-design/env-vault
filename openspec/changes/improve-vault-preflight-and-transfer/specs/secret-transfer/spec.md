# Spec Delta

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

### Requirement: Import authentication and validation

Import SHALL authenticate and decrypt the whole container before any write. A
wrong passphrase and a modified container SHALL fail identically with
`BUNDLE_AUTH_FAILED` (exit `5`), message `Unable to decrypt the container`.
Decrypted service and secret names SHALL be validated with the ordinary rules
and fail with `BUNDLE_INVALID`; for a planned or actual write, a service name that `pass` cannot store SHALL
fail with `USAGE` when `pass` is selected. When the backend reports that two
entries address the same record (on Windows, case variants of service or
name), import SHALL fail with `BUNDLE_INVALID` for every conflict policy.

#### Scenario: Wrong passphrase

- **WHEN** the user enters a wrong passphrase at the import prompt
- **THEN** env-vault exits `5` with `BUNDLE_AUTH_FAILED` and no secret is written

## ADDED Requirements

### Requirement: Offline container verification

`import --verify-only <path>` SHALL authenticate and validate the container and
its names using ordinary passphrase rules, then stop before any backend
selection, identity, size-for-write or conflict checks. Success SHALL report
only verify_only=true, version and secret_count in data. Combining this mode
with --dry-run or an explicit --on-conflict SHALL fail with USAGE before
prompting. An invalid test gate SHALL still fail before consuming stdin.

#### Scenario: Existing records or unavailable destination

- **WHEN** the owner verifies an authentic, structurally valid file and enters the right passphrase
- **THEN** verification succeeds without opening a store, writing entries or printing their names

#### Scenario: Damaged ciphertext

- **WHEN** authentication fails during verification
- **THEN** the command exits 5 with BUNDLE_AUTH_FAILED just as for import
