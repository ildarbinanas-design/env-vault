# End-to-end CLI verification

The E2E suite is a black-box compatibility boundary for env-vault. It invokes
only a real, native `env-vault` executable with `os/exec`; it does not import
`internal/cli` or any other production package. The normal pass uses a
release-like `go build -trimpath` binary (or an unpacked release artifact). A
separate pass builds an instrumented binary with
`go build -trimpath -cover -coverpkg=./...` and collects subprocess coverage
through its own `GOCOVERDIR`.

The canonical scenario manifest is [`e2e/scenarios.json`](../e2e/scenarios.json).
It is the machine-readable source for
`feature/requirement -> scenario ID -> Go test -> platforms -> result`.
All listed scenarios are critical. A missing or unexpected skip fails the job.
The manifest retains the legacy `atomic` scenario ID and requirement wording.
On Windows those scenarios assert complete readable YAML, preservation of the
prior file before replacement, and removal of temporary siblings; they do not
claim an operating-system atomicity guarantee that Go does not provide.
The semantic suite hash covers the scenario/harness sources plus the runner,
normalization, validation, and rendering code that interprets their reports.
Generated reports are excluded. In the isolated reporting-tool file, only the
two version pin values are canonicalized; the checksum pin and every other byte
remain hashed.
Every report records that hash, so it names the exact scenario and runner code
that produced it.

## Isolation and secret safety

Every scenario uses a unique `t.TempDir` and separately sets `HOME`,
`XDG_CONFIG_HOME`, `APPDATA`, `USERPROFILE`, `TMPDIR`, `TMP`, and `TEMP`. The
only backend available to the subprocess is the insecure test backend, enabled
by all three required gates:

```text
ENV_VAULT_BACKEND=test
ENV_VAULT_ALLOW_INSECURE_TEST_BACKEND=1
ENV_VAULT_TEST_STORE=<scenario os.TempDir descendant>
```

The suite never selects Keychain, Credential Manager, Secret Service, KWallet,
or `pass`, and it performs no network access. The real stores are covered
separately: after E2E, each native CI job runs `scripts/backend-smoke.sh`
against the release binary, which stores, checks, lists, reads through `exec`,
overwrites with `--verify`, and deletes one random value in Credential Manager,
a throwaway macOS keychain, or `pass` with a throwaway GPG key.
On the disposable macOS runner the smoke test also locks only its temporary
keychain, requires prompt refusal with exit 4 before child launch, unlocks
that keychain and verifies value delivery on a new invocation.
The backend smoke test fails if the output scan finds a generated value or
cannot complete. Diagnostics include the failed step and exit status where
available. Captured stdout and stderr stay private even after a clean scan.

Each scenario generates random sentinels at runtime and keeps them out of
argv and the repository. Tests scan stdout, stderr, normalized contracts,
saved files and symlink targets for each value in plain text, standard and
URL-safe Base64 (with or without padding), and lowercase and uppercase hex.
URL escaping leaves the generated letters, digits and underscores unchanged.
Only the private test-store file is exempt. It is deleted with the scenario
temporary directory.

The runner receives only SHA-256 evidence of sentinel creation. It looks for
the fixed prefix in the same encodings in raw test JSONL, JUnit, coverage
reports, summaries, contracts, the failure bundle and `$GITHUB_STEP_SUMMARY`.
It redacts matching tokens and fails the run. The invalid-passphrase test
also checks its eight-character input locally because it lacks the prefix.
These scans run independently of [`exec` masking](security.md#child-output).
The CLI matches injected values and their supported encodings on each child
output stream. The test runner also checks the artifacts that CI publishes.

Every CLI subprocess has a hard deadline. Timeout cleanup terminates the
process tree. Concurrency and signal tests use readiness files and bounded
polling, not sleeps. Tests do not run in parallel, and burn-in uses shuffled
order without rerunning failed tests. The runner records and requires three
distinct full-suite scenario-order seeds and five distinct locking-suite seeds.
The secret lifecycle scenario also checks the 65536-byte stdin boundary and
oversized-write refusal. On macOS/Linux it drives the built CLI through a
pseudo-terminal to verify long hidden input, editing, overflow, and terminal
restoration, then checks delivery using only length and SHA-256. Missing PTY
access fails this native scenario instead of silently skipping it.
Before the binary suite, every native matrix job runs the config package once;
Windows additionally runs the focused concurrent save/read test ten times in
one process as a sequential burn-in. Any failed repetition fails the job.

The Windows package suite also proves the real bounded replacement path with a
non-delete-shared read handle. The test holds that handle, starts replacement,
observes the first whitelisted Win32 failure, proves replacement has not
completed, releases the handle, and requires successful completion with the
new complete file. Its test log records the underlying Win32 errno, attempt
count, and elapsed time. Normal config reads use `FILE_SHARE_DELETE`, so a
reader can continue reading the prior complete file while the pathname is
replaced; partial reads and delete-before-replace are not accepted.

On Windows, the coverage-instrumented binary also exercises the native config
replacement retry deterministically. Only when the insecure test backend's
full gate, the E2E child marker, and `GOCOVERDIR` are all present, the runtime
confirms that the executable was built with `go build -cover`, and the
store/config paths remain inside the isolated scenario root, replacement of an
existing regular test config returns one synthetic
`ERROR_SHARING_VIOLATION` before calling the root-relative atomic rename. Existing
profile/concurrency assertions therefore fail if the bounded retry stops
working. Release-like binaries and all real keyring backends cannot activate
this testability hook. A process that supplies every E2E request gate without
the coverage build identity fails closed instead of silently bypassing the
exercise, so the instrumented Windows job cannot pass if detection regresses.

## Supported platform matrix

| Platform ID | Native runner | Release-like artifact |
|---|---|---|
| `linux-amd64` | `ubuntu-latest` | `tar.gz`, CGO disabled |
| `linux-arm64` | `ubuntu-24.04-arm` | `tar.gz`, CGO disabled |
| `darwin-amd64` | `macos-15-intel` | `tar.gz`, CGO enabled |
| `darwin-arm64` | `macos-15` | `tar.gz`, CGO enabled |
| `windows-amd64` | `windows-latest` | `zip`, CGO disabled |

`PROFILE_SYMLINK_REJECTED` and `EXEC_SIGNAL_FORWARDING` have explicit expected
skips on `windows-amd64`: unprivileged symlink creation is not guaranteed on
hosted Windows runners, and Unix signal forwarding has no Windows equivalent.
No other critical scenario may skip.

## Functional coverage matrix

`P5` means every platform the suite runs on. CI runs it on one target per
operating system, `linux-amd64`, `darwin-arm64`, and `windows-amd64` (ADR 0011);
CI and the release workflow still build all five targets above and smoke-test
them against the real secret store. `Unix + expected Windows skip` means
the manifest still requires the Windows result, but records the intentional
skip instead of silently dropping the platform.

| Feature or requirement | Scenario ID | Go test | Platforms |
|---|---|---|---|
| Root `--help`; zero exit; stdout/stderr separation | `CLI_HELP_ROOT` | `TestE2E/CLI_HELP_ROOT` | P5 |
| Help for every public command and subcommand | `CLI_HELP_SUBCOMMANDS` | `TestE2E/CLI_HELP_SUBCOMMANDS` | P5 |
| `--version` and `version` print the exact line from the binary's Go build information, JSON carries every build field, and in CI the commit is the checked-out commit | `CLI_VERSION_FORMS` | `TestE2E/CLI_VERSION_FORMS` | P5 |
| Missing commands/arguments and unknown flags | `CLI_ARGUMENT_ERRORS` | `TestE2E/CLI_ARGUMENT_ERRORS` | P5 |
| Stable usage exit code and human/machine stream separation | `CLI_ARGUMENT_ERRORS` | `TestE2E/CLI_ARGUMENT_ERRORS` | P5 |
| Exact non-secret text contracts for secret and profile lifecycles | `TEXT_OUTPUT_CONTRACTS` | `TestE2E/TEXT_OUTPUT_CONTRACTS` | P5 |
| Secret set reports created, then overwritten with the same record ID and a verified read-back | `TEXT_OUTPUT_CONTRACTS` | `TestE2E/TEXT_OUTPUT_CONTRACTS` | P5 |
| Secret set through stdin | `SECRET_LIFECYCLE` | `TestE2E/SECRET_LIFECYCLE` | P5 |
| Existing and missing secret checks | `SECRET_LIFECYCLE` | `TestE2E/SECRET_LIFECYCLE` | P5 |
| Secret list metadata without values | `SECRET_LIFECYCLE` | `TestE2E/SECRET_LIFECYCLE` | P5 |
| Confirmed delete and repeated delete | `SECRET_LIFECYCLE` | `TestE2E/SECRET_LIFECYCLE` | P5 |
| Invalid secret names and traversal forms | `SECRET_VALIDATION_SECURITY` | `TestE2E/SECRET_VALIDATION_SECURITY` | P5 |
| Invalid service names and traversal forms | `SECRET_VALIDATION_SECURITY` | `TestE2E/SECRET_VALIDATION_SECURITY` | P5 |
| Custom-service set/check/delete and isolation from the default-service list | `SECRET_LIFECYCLE` | `TestE2E/SECRET_LIFECYCLE` | P5 |
| Reject positional/flag/non-stdin secret-value channels before backend access | `SECRET_VALIDATION_SECURITY` | `TestE2E/SECRET_VALIDATION_SECURITY` | P5 |
| Profile create and duplicate create | `PROFILE_LIFECYCLE` | `TestE2E/PROFILE_LIFECYCLE` | P5 |
| Profile completion and diagnostic readiness, missing, collision and unavailable states | `PROFILE_LIFECYCLE` | `TestE2E/PROFILE_LIFECYCLE` | P5 |
| Add, show, and remove mappings | `PROFILE_LIFECYCLE` | `TestE2E/PROFILE_LIFECYCLE` | P5 |
| Remove absent mapping | `PROFILE_LIFECYCLE` | `TestE2E/PROFILE_LIFECYCLE` | P5 |
| Multiple mappings and idempotent identical add | `PROFILE_LIFECYCLE` | `TestE2E/PROFILE_LIFECYCLE` | P5 |
| Default/local/global/explicit config targets and local precedence | `PROFILE_TARGETS_CHECK_SECRET` | `TestE2E/PROFILE_TARGETS_CHECK_SECRET` | P5 |
| Mutually exclusive local/global selectors | `PROFILE_TARGETS_CHECK_SECRET` | `TestE2E/PROFILE_TARGETS_CHECK_SECRET` | P5 |
| `--check-secret` success and fail-before-lock/no-mutation behavior | `PROFILE_TARGETS_CHECK_SECRET` | `TestE2E/PROFILE_TARGETS_CHECK_SECRET` | P5 |
| Exact `ENV_NAME` conflict | `PROFILE_COLLISIONS_PERSISTENCE` | `TestE2E/PROFILE_COLLISIONS_PERSISTENCE` | P5 |
| Case-insensitive `ENV_NAME` collision | `PROFILE_COLLISIONS_PERSISTENCE` | `TestE2E/PROFILE_COLLISIONS_PERSISTENCE` | P5 |
| Persistence across separate processes | `PROFILE_COLLISIONS_PERSISTENCE` | `TestE2E/PROFILE_COLLISIONS_PERSISTENCE` | P5 |
| Same-directory replacement and readable YAML | `PROFILE_ATOMIC_PERMISSIONS` | `TestE2E/PROFILE_ATOMIC_PERMISSIONS` | P5 |
| Private config/lock permissions and no stale temp files | `PROFILE_ATOMIC_PERMISSIONS` | `TestE2E/PROFILE_ATOMIC_PERMISSIONS` | P5 |
| Final config and lock target symlink defenses | `PROFILE_SYMLINK_REJECTED` | `TestE2E/PROFILE_SYMLINK_REJECTED` | Unix + expected Windows skip |
| Exec with profile | `EXEC_PROFILE_DIRECT_MULTI` | `TestE2E/EXEC_PROFILE_DIRECT_MULTI` | P5 |
| Exec with direct `--secret` | `EXEC_PROFILE_DIRECT_MULTI` | `TestE2E/EXEC_PROFILE_DIRECT_MULTI` | P5 |
| Exec with multiple and combined mappings | `EXEC_PROFILE_DIRECT_MULTI` | `TestE2E/EXEC_PROFILE_DIRECT_MULTI` | P5 |
| Environment inheritance | `EXEC_ENV_MODES` | `TestE2E/EXEC_ENV_MODES` | P5 |
| Inherited collision rejection | `EXEC_ENV_MODES` | `TestE2E/EXEC_ENV_MODES` | P5 |
| `--override-env` | `EXEC_ENV_MODES` | `TestE2E/EXEC_ENV_MODES` | P5 |
| `--clean-env` | `EXEC_ENV_MODES` | `TestE2E/EXEC_ENV_MODES` | P5 |
| Preserve argv spaces, quotes, symbols, Unicode, and slashes | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | P5 |
| Child stdin passthrough | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | P5 |
| Default masking of an injected value on both streams of a failing child | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | P5 |
| Child stdout/stderr and CRLF byte passthrough without injection | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | P5 |
| Exact child exit-code propagation | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | P5 |
| Resolution failure prevents child launch | `EXEC_MISSING_SECRET_NO_CHILD` | `TestE2E/EXEC_MISSING_SECRET_NO_CHILD` | P5 |
| Missing command exit 127; non-executable command exit 126 where applicable | `EXEC_MISSING_SECRET_NO_CHILD` | `TestE2E/EXEC_MISSING_SECRET_NO_CHILD` | P5 |
| Signal forwarding after explicit readiness | `EXEC_SIGNAL_FORWARDING` | `TestE2E/EXEC_SIGNAL_FORWARDING` | Unix + expected Windows skip |
| Windows direct-process behavior through portable helper | `EXEC_ARG_STREAM_EXIT` | `TestE2E/EXEC_ARG_STREAM_EXIT` | `windows-amd64` |
| Dry secret mutation creates no store | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| Dry profile mutation creates no config or lock | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| Dry exec does not launch the child | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| Dry JSON and JSONL metadata contain no values | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| Dry delete/add/remove preserve existing store/config digests and public state | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| Dry operations create no lock or replacement temporary file | `DRY_RUN_NO_SIDE_EFFECTS` | `TestE2E/DRY_RUN_NO_SIDE_EFFECTS` | P5 |
| JSON envelope and schema fields | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| Exactly one JSONL event and CRLF normalization | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| `--output`, `--quiet`, and private output permissions | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| Quiet exec metadata file with unchanged nonmatching child output on both streams | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| Output-write `RUNTIME_ERROR` exit 1 and opt-in verbose diagnostic | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| Stable structured error codes; no diagnostic mixing | `OUTPUT_JSON_JSONL_FILE` | `TestE2E/OUTPUT_JSON_JSONL_FILE` | P5 |
| Healthy explicitly allowed test backend in text and JSON | `DOCTOR_BACKENDS` | `TestE2E/DOCTOR_BACKENDS` | P5 |
| Requested but incompletely gated test backend in text and JSON | `DOCTOR_BACKENDS` | `TestE2E/DOCTOR_BACKENDS` | P5 |
| Backend unavailable/unsupported warning in text and JSON | `DOCTOR_BACKENDS` | `TestE2E/DOCTOR_BACKENDS` | P5 |
| Incomplete explicit test backend returns `BACKEND_UNAVAILABLE` exit 4 with no native fallback | `DOCTOR_BACKENDS` | `TestE2E/DOCTOR_BACKENDS` | P5 |
| Concurrent profile mutations from separate processes | `CONCURRENCY_PROFILE_MUTATIONS` | `TestE2E/CONCURRENCY_PROFILE_MUTATIONS` | P5 |
| No lost updates, valid YAML, no stale replacement files | `CONCURRENCY_PROFILE_MUTATIONS` | `TestE2E/CONCURRENCY_PROFILE_MUTATIONS` | P5 |
| Bounded lock timeout and `CONFIG_LOCKED` | `LOCK_TIMEOUT_CRASH_INTEGRITY` | `TestE2E/LOCK_TIMEOUT_CRASH_INTEGRITY` | P5 |
| Killed active writer before replacement preserves the prior YAML | `LOCK_TIMEOUT_CRASH_INTEGRITY` | `TestE2E/LOCK_TIMEOUT_CRASH_INTEGRITY` | P5 |
| Lock release after process death permits recovery | `LOCK_TIMEOUT_CRASH_INTEGRITY` | `TestE2E/LOCK_TIMEOUT_CRASH_INTEGRITY` | P5 |
| Exported container is mode `0600` and discloses neither values nor secret names | `TRANSFER_ROUND_TRIP` | `TestE2E/TRANSFER_ROUND_TRIP` | P5 |
| Import restores stored values into an empty backend | `TRANSFER_ROUND_TRIP` | `TestE2E/TRANSFER_ROUND_TRIP` | P5 |
| Offline verification while records already exist | `TRANSFER_ROUND_TRIP` | `TestE2E/TRANSFER_ROUND_TRIP` | P5 |
| Wrong passphrase and rewritten authenticated header both fail closed with `BUNDLE_AUTH_FAILED` | `TRANSFER_REJECTS_TAMPERING` | `TestE2E/TRANSFER_REJECTS_TAMPERING` | P5 |
| Malformed container reports `BUNDLE_INVALID`, and export neither replaces a container without `--force` nor writes during a dry run | `TRANSFER_REJECTS_TAMPERING` | `TestE2E/TRANSFER_REJECTS_TAMPERING` | P5 |
| Unique sentinel per scenario and no output/artifact leakage | all scenarios | `TestE2E/*` plus runner leak gate | P5 |
| Real user keyrings remain untouched | all scenarios | isolated triple-gated harness | P5 |

## Running locally

CI does not fetch the reporting tool inside native matrix jobs. The isolated
[`tools/e2e-reporter`](../tools/e2e-reporter) module pins its complete checksum
graph. The resolve job downloads that graph with three bounded attempts, then
builds the `CGO_ENABLED=0` reporters once and uploads source-SHA- and
attempt-qualified artifacts for the three E2E targets. Each E2E job verifies the downloaded binary's
SHA-256, Go build information, target, and exact `--version` output before
running with `GOPROXY=off`. A missing or incompatible reporter therefore fails
closed without a second network fallback or artifacts from another attempt.

Build the checksum-pinned reporting tool outside the product module; it is not
a production dependency. Candidate matrices require stable `v1.13.0`, whose `x/tools` graph builds with Go 1.26.12 while preserving
JSONL, JUnit, and test exit-code behavior. The builder CI uses emits a binary
and its exact checksum sidecar for each target in a small matrix file:

```sh
jq -n '{include: [{id: "darwin-arm64", goos: "darwin", goarch: "arm64"}]}' \
  > /tmp/env-vault-e2e-targets.json
toolchain="$(GOTOOLCHAIN=go1.26.12 go env GOROOT)"
PATH="$toolchain/bin:$PATH" scripts/release/build-e2e-reporters.sh \
  /tmp/env-vault-e2e-targets.json /tmp/env-vault-e2e-reporters
```

Run every functional, coverage, full burn-in, and locking burn-in pass. With no
binary option, the runner builds the release-like binary itself. Select the
native platform directory (`gotestsum.exe` on Windows) and keep module network
access disabled during execution:

```sh
reporter=/tmp/env-vault-e2e-reporters/darwin-arm64/gotestsum
PATH="$toolchain/bin:$PATH" GOTOOLCHAIN=local GOPROXY=off \
  go run ./e2e/cmd/e2e-runner run \
  --phase candidate \
  --reporter "$reporter" \
  --reporter-checksum "$reporter.sha256"
```

Use an already built native binary or release archive without changing the
suite:

```sh
PATH="$toolchain/bin:$PATH" GOTOOLCHAIN=local GOPROXY=off \
  go run ./e2e/cmd/e2e-runner run --phase candidate \
  --binary ./env-vault --reporter "$reporter" --reporter-checksum "$reporter.sha256"
PATH="$toolchain/bin:$PATH" GOTOOLCHAIN=local GOPROXY=off \
  go run ./e2e/cmd/e2e-runner run --phase candidate \
  --artifact ./dist/env-vault-darwin-arm64.tar.gz \
  --checksum ./dist/env-vault-darwin-arm64.tar.gz.sha256 \
  --reporter "$reporter" --reporter-checksum "$reporter.sha256"
```

The raw Go suite also deliberately accepts a prebuilt binary directly:

```sh
ENV_VAULT_E2E_BINARY="$PWD/env-vault" GOTOOLCHAIN=go1.26.12 \
  go test -json -run '^TestE2E$' ./e2e
```

The runner defaults to three shuffled full-suite iterations and five shuffled
locking/concurrency iterations. These are burn-in executions, not automatic
failure retries. Every failure remains a failure.

CI gives each platform job 90 minutes but passes five-minute suite and
three-minute build/report command deadlines. This leaves enough outer budget
for process-tree cleanup and fail-closed report finalization instead of letting
the hosted runner terminate a hung job before artifacts exist.

## Reports and gates

Each native job writes below:

```text
reports/e2e/<baseline|candidate>/<go-version>/<goos>-<goarch>/
```

The directory contains `junit.xml`, raw `go test` JSONL, `summary.json`,
`summary.md`, `feature-coverage.json`, `feature-coverage.md`, normalized public
CLI `contracts.json`, `metadata.json`, `coverage.out`, `coverage.txt`,
`coverage.html`, burn-in JSONL, `leak-scan.json`, and a sanitized failure
bundle. Metadata records the commit, exact Go version, GOOS/GOARCH, runner OS,
binary and suite SHA-256 values, the compiler version read from the actual
subject with `go version -m`, timestamps, duration, result counts, statement
coverage, expected skips, normalized commands, immutable evidence-file
digests, archive/checksum evidence, the pinned reporter version, and the exact
GitHub repository plus Actions run ID, URL, and attempt (or the explicit
`local` identity). Host repository, home, and temporary paths are replaced by
stable placeholders before persistence.

Reports are finalized even after a test failure, while the original non-zero
status remains authoritative. The runner's `--github-output` option emits
the current platform's exact report directory only after the final read-only
scan and syntax check pass. CI can upload sanitized failure reports, with
unique platform/attempt names and 30-day retention. An interrupted run,
scan error or incomplete bundle prevents upload. Raw JSONL terminal events, JUnit
testcase IDs/counts, burn-in repetitions/seeds, and the statement percentage
recomputed from `coverage.out` are cross-checked against feature and metadata
evidence. Coverage source paths must resolve to checked-in production CLI
files, human-readable reports are regenerated exactly from their machine
evidence, `coverage.txt` and full `coverage.html` are regenerated from
`coverage.out` with the report's exact Go patch toolchain, package percentages
are independently recomputed, and immutable report digests are rechecked.
Each E2E job fails closed if a required file is missing, malformed, or leaked,
if a scenario skips unexpectedly, if critical scenario coverage is below 100%,
or if statement coverage falls below the conservative 60% floor.

A reported 100% critical scenario coverage means that every required manifest
scenario has an accepted result: a pass or its declared platform skip. A pass
checks only the existing assertions; a skip does not execute the behavior.
This percentage does not measure all documented behavior or prove that the
assertions would catch a regression. Audit a critical promise by checking its negative cases and side
effects, then use an independent reproduction or a temporary mutation in an
isolated checkout to verify that the relevant test fails. Never make these
checks against a user's real secrets or keychain.

Each platform's reports stand alone: CI no longer combines them into a
five-platform matrix proof (ADR 0011).

The current symlink contract rejects unsafe final config and lock targets. It
does not claim protection from a hostile same-user process or a pre-existing
symlink in an ancestor directory; that stronger handle-relative filesystem
boundary is a documented residual risk rather than a hidden test exclusion.

## Additional native and compatibility checks

`reusable-quality.yml` retains the full Linux unit/race suite, five native
build/smoke targets, and Windows config burn-in. macOS arm64 and Windows amd64
also run `go test ./internal/... -count=1`; `scripts/check-native-tests.py`
requires the named Darwin PTY/signal and Windows identity tests to pass,
rejecting missing or skipped required scenarios.

`scripts/secret-service-ci.sh` runs a Debian container with a private D-Bus
session, GNOME Keyring, and temporary home/data/runtime directories. Tests
create and unlock a disposable collection, confirm its identity through D-Bus
metadata, and exercise legacy records, profile/label mismatches, missing
attributes, absence, duplicates, and the public CLI lifecycle. Narrow metadata
fault injection covers access errors and deadlines without reading values in
check/list. The container receives no production secrets or host keychains.

`scripts/historical-transfer.sh` fetches exactly
`a79a02b6c079ccaa136b634ea6329a626f316b85` (v0.4.2), checks the SHA, builds that
CLI, exports random default/named-service values, and imports with the current
CLI into a fresh gated test store. Values and passphrase stay in memory or
stdin; no plaintext expectation files or transfer/teststore artifacts are
uploaded. An unavailable baseline or failed scenario fails CI. Ordinary unit
tests do not fetch a baseline or use the network.

Disposable macOS checks do not verify prompts or access decisions in the
owner's login session. The manual observations below cover explicit refusal,
approval, a locked-keychain timeout, and the later
[guarded read and recovery check](#isolated-macos-login-keychain-check-2026-12-20).

## Manual macOS login-session check (2026-10-03)

The owner and an agent exercised the installed Homebrew
[v0.4.3 binary](https://github.com/ildarbinanas-design/env-vault/releases/tag/v0.4.3)
on darwin/arm64. Its version output identified commit
`239d416d80400b1e6c8a1594c72ee18115e5ece2`, Go 1.26.8, and an unmodified build.
`gh attestation verify` passed for that installed binary with the repository,
release workflow, `refs/heads/main`, and exact source commit pinned, and
`--deny-self-hosted-runners` enabled.

The manual harness used runtime-generated values kept in memory, passed them
through stdin, and created two temporary records in the login keychain under
the default service. It captured CLI and child output in memory and checked
for value leaks before reporting results. Exact value delivery was compared
using a digest in memory; neither the value nor its digest was recorded.

| Exercise | Observed result |
| --- | --- |
| Create a temporary record, then `secret check` and `secret list` | Exit 0; check/list returned metadata without reading the stored value. |
| Explicit **Deny** for `exec` while the login keychain was unlocked | Exit 4, `BACKEND_UNAVAILABLE`; the child did not run. A subsequent check returned exit 0, confirming the record remained. |
| Explicit one-time **Allow** for `exec` while unlocked | Exit 0; the child received the exact original value. |
| Read after explicitly locking the login keychain | Locked status was confirmed through the Keychain API. `exec` returned exit 4, `BACKEND_UNAVAILABLE`, without running the child; the record remained. The owner did not confirm a denial or cancellation, so this result does not distinguish either action from a backend timeout. |
| Remove both temporary records | Each deletion returned exit 0; each subsequent check returned exit 3, `MISSING_SECRET`. |

During recovery, a separate temporary helper requested a native unlock
dialog. The owner reported that macOS accepted the password but repeated the
dialog. An independent Keychain API check reported the keychain unlocked
while that helper was still pending. The helper was stopped; the owner later
confirmed that the dialogs had disappeared.
These observations do not establish an env-vault defect or isolate the cause
of the repeated dialogs.

Final API status confirmed the login keychain was unlocked. The default
keychain and search list matched their initial state. The temporary records
and helper scripts were removed; existing records and their access controls
were unchanged. No password or keychain settings were changed.

The controlled follow-up below distinguishes cancellation from timeout.

## Locked macOS login-session follow-up (2026-10-03)

The owner and an agent used the Homebrew
[v0.4.5 binary](https://github.com/ildarbinanas-design/env-vault/releases/tag/v0.4.5)
on macOS 26.6.2 (25G83), darwin/arm64. Homebrew upgraded the installed CLI
from v0.4.3. Its release source was
`933e58f05e00ddfd77df4c0dd0b5cdac0f358a99`; `gh attestation verify` returned
exit 0 for the installed binary with the repository, release workflow,
`refs/heads/main`, exact source commit, and `--deny-self-hosted-runners` pinned.

An independently reviewed temporary harness generated one disposable value
in memory and passed it through stdin to a uniquely named record in the login
keychain. The temporary profile contained only the record name and environment
mapping. The harness checked captured CLI and child output for the value and
selected encodings before emitting only status metadata. A child marker
detected whether the requested command started; the child would compare its
injected value with the original in memory.

The Keychain API confirmed the login keychain was locked immediately before
each `exec` below. The keychain was still locked after each run; the default
keychain and search list matched their initial state.

| Exercise | Observed result |
| --- | --- |
| Owner selected **Cancel** | Exit 4, `BACKEND_UNAVAILABLE`, after 2.605 seconds. Remediation: "Allow env-vault in the system keychain prompt or unlock the keychain, then retry". The child did not start. |
| Owner confirmed no interaction with the prompt until the command exited | Exit 4, `BACKEND_UNAVAILABLE`, after 120.023 seconds. Remediation: "Answer the system keychain prompt or unlock the keychain, then retry". The child did not start. The owner confirmed that the system dialog remained visible after the CLI exited. |

After the clean timeout, the owner selected **Cancel** once and confirmed
that the dialog closed and immediately appeared again. This reproduces the
repeated-dialog observation without interaction during the timeout interval.
The owner reported that manually terminating SecurityAgent after this run did
not stop the recurring windows. A subsequent process-name inspection found
no running env-vault process; the test controller was idle.

Neither run needed the harness watchdog to terminate the CLI. No disposable
value leak was detected in captured CLI or child output. Both failures use
the same public error code; the owner's action, elapsed time, and remediation
distinguish the observations.

An earlier timeout attempt is excluded from the no-interaction result because
the owner reported pressing buttons during it. Its dialog reappeared after
Cancel; the owner completed the requested manual SecurityAgent termination
before the clean repeat. The repeated-dialog cause was not established.

The owner then reported that the system prompt accepted the login-keychain
password but appeared again. The Keychain API confirmed that login was now
unlocked, with the default keychain and search list unchanged. No new `exec`
was started while the dialogs were recurring, so successful child execution
after this timeout remains unverified.

Cleanup completed: deletion of the exact temporary record returned exit 0;
the subsequent `secret check` returned exit 3, `MISSING_SECRET`. Final API
status confirmed the initial unlocked state, default keychain, and search
list were restored. The controller exited and its temporary script and
metadata-only profile were removed. The password was entered only by the
owner in the macOS dialog. After cleanup, the owner needed several further
Cancel actions, then confirmed that no dialogs remained or reappeared.

The clean repeat confirms that the command timeout does not guarantee that
the native dialog disappears or stays closed after Cancel. It does not
establish which component retains or reopens the dialog.

## Isolated macOS login keychain check (2026-12-20)

The [Homebrew v1.0.1 release](https://github.com/ildarbinanas-design/env-vault/releases/tag/v1.0.1)
passed the locked-read and recovery check on macOS 26.6.2 (25G83), arm64.
The installed binary matched the attested release from
`e14f1503ae76b710871e38c48fa354bcf04b1b03`. A separate standard account
ran the check in its own graphical session. The owner's login keychain
was outside the test.

An earlier setup attempt stopped before locking. The operator confirmed
cleanup of that attempt's disposable item. The harness verified its owning
keychain, deleted it and confirmed `MISSING_SECRET` before starting again.

The harness created a fresh item through stdin and verified from metadata
that it belonged to the test account's login keychain. It confirmed the
lock with `SecKeychainGetStatus` before and after each locked read. The
operator reported no prompt after locking or during either invocation,
including the ten-second observation period after each.

| Invocation with the same item | Elapsed | Result |
|---|---:|---|
| Required mapping, locked | 14 ms | Exit 4, `BACKEND_UNAVAILABLE`, no child |
| Optional mapping, locked | 10 ms | Exit 4, `BACKEND_UNAVAILABLE`, no child |
| Fresh `exec` with the required mapping after manual unlock | 8,741 ms | Exit 0, child started and verified the value in memory |

Both refusals returned the remediation "Unlock the keychain containing this
item in Keychain Access, then retry". The successful invocation included
one-time access approval. The operator reported no recurring dialog.
The harness deleted the item and confirmed exit 3, `MISSING_SECRET`.
The login keychain was unlocked again and the default and search list
matched their initial state.

This closes the check for an already locked login keychain. A relock
between the status check and the data request remains possible. This run
did not exercise dismissal of a dialog already open at timeout.

### Procedure for a repeat check

- Use a separate macOS test account and its login keychain. Create a disposable
  record with a runtime-generated value supplied through a hidden prompt or
  stdin. Leave the owner's working keychain untouched. Record the test
  account's initial lock state, default keychain and search list.
- Confirm that the keychain containing the disposable item is locked.
  Run `exec` with that item mapped. Expect exit 4, `BACKEND_UNAVAILABLE`,
  unlock guidance and no child, without an unlock prompt or a two-minute
  wait. Check that the keychain remains locked and no dialog appears after
  exit. Repeat for an optional mapping only if no dialog appeared.
- Unlock the test keychain manually. Run a fresh `exec`, approve ordinary
  item access if prompted, and verify that the child starts, checks the
  injected value in memory and exits successfully without printing it.
- If testing an unrelated access prompt on an unlocked item, record explicit
  cancellation and an unattended timeout as separate cases. A timeout does
  not dismiss a system dialog. Start no further attempt while one is open.
- Record elapsed time, exit code, structured error and remediation, whether
  the child started, the operator's actions, and whether dialogs remained or
  reappeared. Do not record secret values or their digests.
- If dialogs recur, stop the check and issue no further access requests.
  After recovery, delete the temporary record, confirm its absence, and
  verify the keychain's initial lock state, default selection, and search list
  are restored.
