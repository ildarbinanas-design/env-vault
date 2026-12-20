# Spec Delta

## MODIFIED Requirements

### Requirement: Generated formula

`Formula/env-vault.rb` SHALL be written only by the env-vault release workflow
from the published release, never by hand. It SHALL define `class EnvVault`
with `desc`, `homepage`, a single top-level line `version "X.Y.Z"` and
`license "MIT"`; under `on_macos`, `depends_on macos: :sequoia` and one `url`
and `sha256` pair for arm and for intel; under `on_linux`, one pair for arm
and for intel. Every `url` SHALL point to
`https://github.com/ildarbinanas-design/env-vault/releases/download/vX.Y.Z/env-vault-<target>.tar.gz`
and every `sha256` SHALL equal the published sidecar checksum. `install` SHALL
install the `env-vault` binary into `bin` and `README.md`, `LICENSE` and
`THIRD_PARTY_NOTICES.md` into `doc`. The updated formula SHALL generate and install bash,
zsh and fish completion scripts from the installed binary.

#### Scenario: Hand-edited formula

- **WHEN** a pull request changes a checksum in `Formula/env-vault.rb` by hand
- **THEN** the tap's `pins` check fails because the formula no longer matches the published sidecars

### Requirement: Tap acceptance check

A formula change SHALL reach the tap's `main` only through a pull request
whose head passed the required check `test`. `test` SHALL pass only when both
of these job groups pass:

- `formula`, for env-vault on `ubuntu-24.04` (x86_64), `macos-15` (arm64) and
  `macos-15-intel` (x86_64): `brew style`, `brew audit --strict
  --except=version`, `brew install` and `brew test` of the checked-out tap,
  with Homebrew auto-update disabled;
- `pins`: the checker's unit tests, then a byte-for-byte comparison of the
  complete formula with its reviewed template after substituting only the
  version and the four checksums downloaded from the release's published
  sidecars. Versions up to 0.4.3 SHALL use the frozen version-only template;
  versions 0.4.4 through 0.4.9 SHALL use the frozen profile-test template;
  later versions SHALL use the template with shell completion. The checker SHALL NOT
  evaluate the formula's Ruby.

#### Scenario: Generated formula from a new release

- **WHEN** the release workflow opens the `env-vault vX.Y.Z` pull request
- **THEN** auto-merge waits until `test` passes on that head, then squash-merges it

#### Scenario: Template drift

- **WHEN** the release generator changes the formula structure without a matching template change in the tap
- **THEN** `pins` fails and the formula update cannot merge
