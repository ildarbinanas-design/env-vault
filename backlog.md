# env-vault Backlog

## P0

No open P0 items. See the [completed checks](#completed).

## P1

No open P1 items. See the [completed checks](#completed).

## P2

Numbers refer to the [OpenSpec questions](openspec/open-questions.md).

- Make human profile output safe for terminals and clarify repeat additions
  and case matching on removal (questions 1–3).
- Clarify JSONL help, transfer summaries, backend checks on dry runs and
  unsupported backend reporting in `doctor` (questions 5–7 and 9).
- Require evidence of the historical transfer, isolated Secret Service
  integration and ten Windows concurrency test passes in CI. A successful
  test command can hide an empty selection or a skipped integration test.
- Review Linux arm64 tap coverage and release authorization wording
  (questions 13–14).

## Deferred

Apply [ADR 0013](docs/adr/0013-owner-benefit-scope.md) to all priorities.
Start work for a concrete owner benefit or demonstrated risk, with costs
proportionate to a single-user CLI. Security and approval boundaries apply.

- Revisit GoReleaser if it can address a measured maintenance cost. Consider
  Nexus publishing or a Debian package when a deployment requires it.
- Consider optional mappings and custom services in profiles when needed
  (questions 4 and 8).
- Consider Vault, 1Password or KeePassXC for an actual user workflow.
  Passwork requires separate design and explicit approval.
- Defer expiry metadata and reminders until a trusted source provides expiry
  dates. A local write date alone cannot establish when a credential expires.
- Defer named operations that bind a reviewed command to its required mappings.
- Defer an MCP server and agent policies for selecting permitted named
  operations without returning secret values to agents.
- Enterprise policy hooks have no current single-user use case.
- Any rotation helper requires manual invocation each time. The
  [project charter](docs/project-charter.md#current-non-goals) excludes
  scheduled or triggered automatic rotation.

## Completed

- CLI failure handling (P1, questions 10 and 11). A failed metadata write
  now identifies the operation that succeeded. `exec` checks the executable
  before backend selection in normal and dry runs, then checks again before
  launching a real child. See the [output](openspec/specs/cli-output/spec.md#requirement-metadata-write-failure-handling)
  and [command validation](openspec/specs/exec/spec.md#requirement-command-validation)
  contracts.
- Locked macOS login keychain and recovery (P0, 2026-12-20). In a separate
  graphical session, Homebrew v1.0.1 refused both required and optional
  reads without a dialog or child launch. A fresh `exec` delivered the same
  value after manual unlock and one-time approval. See the
  [observations and limits](docs/e2e.md#isolated-macos-login-keychain-check-2026-12-20).
- Profile diagnostics, offline container verification, exact service
  selection, encoded E2E leak checks and profile completion are implemented.
  The Homebrew formula installs the completions.

- Manual macOS login-session check on 2026-10-03 using the Homebrew v0.4.3
  binary: set/check/list, explicit refusal, one-time approval, exact value
  delivery to the child, and removal of the temporary records passed. See
  [session observations and limits](docs/e2e.md#manual-macos-login-session-check-2026-10-03).
- Secret import/export. **Delivered 2026-08-14,
  [ADR 0010](docs/adr/0010-encrypted-secret-transfer-container.md):** the
  original P1 scoping ("profile import/export without values") was dropped as
  solving the wrong half — profile mappings hold no values and already travel
  with the repository, while keychain values do not travel at all. `export`
  and `import` therefore move secret values as AES-256-GCM ciphertext under an
  Argon2id-derived passphrase, and carry no profile data. The owner's
  authorization on that date is also the explicit ADR 0008 "does this serve
  PersonalOS" decision for this item.
- Public GitHub binary releases for Linux, macOS, and Windows.
- Homebrew formula distribution with automatic tap updates and tap CI.
- Release migration #107 completed on 2026-09-29 (ADR 0011): pushes to `main`
  maintain the Release Please PR; its owner-authorized merge publishes the
  release. No tag-triggered workflow remains.
- Native CI covers disposable macOS keychains, Windows Credential Manager,
  Linux `pass`, and an isolated Debian Secret Service session. Unit/race tests,
  all five build targets, Windows config burn-in, and pinned v0.4.2 container
  import compatibility remain required. Native login-session observations
  are recorded separately.
- Pinned automated license gate before release publication.
- Verify public GitHub repository settings after first push. **Verified
  2026-07-30** by the release planning check. ADR 0011 (2026-09-29) removed
  that per-release check; repository and ruleset settings are now checked
  during audits, last on 2026-09-27.
- Confirm no secret values in logs with regression test. **Verified
  2026-07-30:** `docs/e2e.md` — every E2E scenario creates a random sentinel
  value and a fail-closed "runner leak gate" (P5, mandatory for all
  scenarios) scans stdout/stderr/artifacts/summaries for it.
- Revoke the one-time GitHub token used for initial publication. **Confirmed
  by the owner 2026-08-09.** This is an account-level fact
  (github.com/settings/tokens) and is not observable from repository state,
  so the confirmation is the owner's, not a repository check. It covers any
  classic/fine-grained PAT created during the 2026-07-05/06 bootstrap window
  (see ADR 0000), independent of the scoped release tokens documented in
  `docs/release-external-settings.md`.
- macOS distribution trust. **Decided 2026-08-09,
  [ADR 0009](docs/adr/0009-no-code-signing-homebrew-only-macos-distribution.md):**
  Developer ID signing and notarization will not be implemented; the Homebrew
  tap is the only supported macOS install path. Closes the credential-policy,
  browser-download test matrix, and notarizable-packaging questions.
