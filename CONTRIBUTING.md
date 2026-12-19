# Contributing to env-vault

env-vault accepts changes through pull requests to `main`. Keep changes small,
preserve the security rules in `AGENTS.md`, and run the relevant local checks
before requesting review.

## Pull request titles

The pull request title becomes the squash commit subject and is consumed by
Release Please v5. Use Conventional Commits syntax:

```text
type(optional-scope): concise description
```

Accepted types are:

- `feat` for user-visible capability;
- `fix` for a user-visible correction, including a dependency update;
- `perf` for a measurable performance improvement;
- `refactor` for behavior-preserving production restructuring;
- `docs`, `test`, `build`, `ci`, and `chore` for their corresponding
  maintenance changes, including release pipeline fixes (`ci:` or `build:`,
  never `fix(release)`);
- `revert` for a reverted change.

Use `!` after the type or scope and explain `BREAKING CHANGE:` in the pull
request body when compatibility is intentionally broken. The repository uses
`PR_TITLE` and `PR_BODY` for squash commits so both reviewed fields reach
Release Please. Examples:

```text
feat(profile): support profile descriptions
fix(exec): report a missing profile before running the command
docs: explain test-backend isolation
feat(exec)!: change child environment precedence
```

The checked-in Release Please configuration is the source of truth for the
exact version calculation and changelog sections. Only product changes are
visible and request a release (ADR 0011): `feat` requests a minor version, an
explicit breaking change a major version (`bump-minor-pre-major` is not set, so
also below 1.0.0), and `fix`, `perf`, and `revert` a patch. `docs`, `ci`,
`build`, `test`, `refactor`, and `chore` are hidden, so a change to the
pipeline or the documentation creates no release and no macOS Keychain prompt
after `brew upgrade`. Never select a version by creating or moving a tag; the
generated release pull request is the review boundary for any exceptional
version choice.

Do not rebase-merge a pull request. The protected branch uses the reviewed pull
request title as the deterministic squash subject so release planning sees the
same Conventional Commit that reviewers approved.

## Documentation and release notes

Update durable documentation in the same pull request as the behavior or
operator contract it describes. In particular:

- update the affected specification in `openspec/specs/` for any change to
  behavior, output, exit codes or the release pipeline, and run
  `openspec validate --specs --strict`; a contract change goes through an
  OpenSpec change proposal with delta specs;
- update `README.md` for user-facing installation or CLI behavior;
- update `docs/design.md` for architecture and trust-boundary changes;
- update `RELEASING.md` and `docs/release-external-settings.md` for release or
  repository-setting changes;
- do not hard-code the current product release in examples when `vX.Y.Z` or a
  link to the latest release expresses the contract.

Release Please owns the version entry and generated release section in
`CHANGELOG.md`. Review that generated diff like code. Do not manually create a
release tag or GitHub Release to compensate for a missing changelog entry.

Merging the generated release pull request is an explicit authorization to
publish its exact manifest version. The `release.yml` run for the merge commit
then tags it, builds, attests, and publishes the release, and opens the
Homebrew tap pull request; see `RELEASING.md`.

## Local checks

Run the checks appropriate to the change. The full release-quality set is:

```sh
gofmt -w $(git ls-files '*.go')
git diff --check
GOTOOLCHAIN=go1.26.12 go mod tidy -diff
GOTOOLCHAIN=go1.26.12 go mod verify
GOTOOLCHAIN=go1.26.12 go test ./...
GOTOOLCHAIN=go1.26.12 go vet ./...
GOTOOLCHAIN=go1.26.12 scripts/vuln-check.sh
GOTOOLCHAIN=go1.26.12 go test -race ./...
GOTOOLCHAIN=go1.26.12 scripts/smoke.sh
GOTOOLCHAIN=go1.26.12 scripts/license-check.sh
GOTOOLCHAIN=go1.26.12 python3 scripts/third-party-notices.py
```

After updating Go or CLI modules, update the direct dependency table in
`THIRD_PARTY_NOTICES.md` and regenerate the texts with
`GOTOOLCHAIN=go1.26.12 python3 scripts/third-party-notices.py --write`.
Review the changed licenses and notices. The generator uses the module
roots for all five targets. Check for additional nested notices when adding
dependencies. Release builds compare each binary's linked versions and the
corresponding texts before upload.

The local vulnerability scan covers the host build. CI runs the same
source scan on Linux, macOS and Windows with the toolchain from `go.mod`.

Release-script tests require Bash 4 or newer on `PATH`, plus `sha256sum`,
`base64`, and GNU `tar` for the archive tests. macOS ships Bash 3 and BSD
utilities. Put the newer shell and GNU tar first on `PATH` to run those
tests locally. A test that cannot find
its required tool skips with a prerequisite message; a skipped test is not a
successful release-script check.

The protected pull request checks remain authoritative for the native Linux,
macOS, and Windows build, license, smoke, and E2E matrices.
