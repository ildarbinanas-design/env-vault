# Security

## Secret Handling

env-vault keeps secret values out of its own messages, config, logs, docs,
CI metadata, JSON and JSONL envelopes, and evidence bundles.

Secret input is limited to:

- a hidden interactive prompt;
- `--stdin`, which trims exactly one trailing line ending (`\n` or `\r\n`). It
  refuses a terminal, which would echo the value; there the hidden prompt is
  the way in. env-vault sees only its own stdin: where a terminal echoes into
  a pipe, as in Git Bash without ConPTY or `ssh host 'env-vault … --stdin'`
  without `-t`, it cannot tell, so pipe the value from a file or a command
  there instead of typing it.

There is no `secret get` command and no command-line flag for passing a secret value.

`secret set` and the values selected for writing by `import` have a common
65536-byte (64 KiB) maximum. A backend's smaller positive limit takes precedence;
Windows Credential Manager permits 2560 bytes. `SECRET_TOO_LARGE` reports the
effective limit in its remediation in both human and machine output. `--stdin`
reads at most the common limit plus three bytes, removes exactly one LF or CRLF,
then checks the size before constructing a store. Smaller backend limits are
checked before the first existence check or write in `secret set`.

This is a new-write restriction. Existing larger values remain available to
`secret check`, `exec` and `export`, subject to the existing OS and container
limits. `secret check` checks metadata without retrieving the value.

On macOS and Linux, hidden secret and transfer-passphrase prompts accept long
pasted lines without truncation. LF or CR ends a line. Backspace (`0x7f` or
`0x08`) removes a complete final UTF-8 character, or one byte for an invalid
UTF-8 tail; Ctrl+U clears input, and Ctrl+W removes trailing Unicode whitespace
and the preceding word. Ctrl+D ends an empty prompt and otherwise has no
effect. The export prompts each consume one line, even when the passphrase
and confirmation arrive in the same paste. Export recognizes CRLF between
entries as a single line ending. On rejection it discards input already
queued on the terminal before restoring echo. This can discard other queued
keystrokes and cannot cover input sent after the prompt closes. Windows/BSD prompt editing is
unchanged, and the secret-value limit does not limit transfer passphrases.

Once a hidden secret line exceeds 65536 bytes, further bytes are discarded
through Enter, including any editing keys. The retained input is wiped on a
best-effort basis, the terminal is restored, and the command returns
`SECRET_TOO_LARGE` without opening the backend. Editing cannot rescue an
already oversized line. Removed characters and replaced input buffers are
also wiped on a best-effort basis; Go may still retain copies in memory.

On macOS and Linux, hidden prompts interrupted by SIGINT, SIGTERM, SIGHUP or
SIGQUIT discard partially typed input before restoring the terminal. Inherited
ignored SIGINT/SIGHUP remain ignored. SIGKILL cannot be handled or restore
terminal state.

## Child output

Only run trusted commands. The child receives the original values and can
forward them. By default, `exec` checks stdout and stderr for these forms of
each nonempty value injected for this run.

- The original bytes, including one-byte values and matches in binary data.
- Standard and URL-safe Base64, with or without padding.
- Lowercase or uppercase hex, with no prefix or with `0x` or `0X`.
- URL query escaping (spaces become `+`), URL path segment escaping (spaces
  become `%20`), and every byte written as a percent escape. The hex digits
  in the escapes can be all uppercase or all lowercase. Unescaped letters
  keep their original case.

Matches must be contiguous in one stream, even if they span several writes.
Overlapping matches produce a single `[REDACTED]`. Short matches can change
unrelated output. The filter does not reconstruct fragments split across
streams. Other transformations, such as Base64 of a larger message that
includes the value, can escape detection. The filter does not search for
other stored secrets or inherited variables. Files written directly by the
child, network traffic and other channels bypass the filter.

`exec --no-mask` restores direct output for a command that needs a terminal
or byte-for-byte output. Any value the child prints can then reach logs,
recordings and downstream commands. Check both destinations before opting out.

## Transfer Containers

`export` writes values from the selected keychain services to one encrypted
file; `import` restores them into the keychain on another machine. The format is AES-256-GCM
under a key derived with Argon2id (64 MiB, three passes, four lanes), with the
header authenticated and the key-derivation parameters bounds-checked before
any key is derived. Secret names and values live inside the ciphertext. The
cleartext header exposes the creation time, tool version and encryption
parameters; the file length is visible too. See
[ADR 0010](adr/0010-encrypted-secret-transfer-container.md).

A container carries values only. Profile mappings stay in YAML, contain no
values, and can be versioned with the consuming project. They are already
portable; duplicating them into the container would widen what a leaked
container discloses. This repository ignores its own local `.env-vault.yaml`
and lock file, as explained in [README.md](../README.md#profiles-and-config).

Export covers the default keychain service plus any service named explicitly
with `--with-service` (literal) or `--with-services` (list). Use the literal
selector for names with commas or edge whitespace. Verify the planned
selection with a dry run. A keychain cannot enumerate the services an application
has used, so a secret stored under a custom service is silently absent from a
container unless that service is named again on export.

The passphrase is read from a hidden terminal prompt only. There is no
passphrase flag, environment variable, or file. Export asks twice and compares,
because a mistyped passphrase produces a container nobody can open. The single
exception is stdin input while the complete insecure test-backend gate is
active, which exists so the E2E suite can round-trip without a terminal.

`import --verify-only` uses that same input policy and decrypts the payload
in memory. It checks authentication, structure and names, then discards
the values without consulting a destination. Its summary discloses the
format version and record count. A valid file may still omit a service,
exceed a destination limit or conflict with existing records.

Understand what a container costs you before writing one:

- **Its strength is the passphrase, not the operating system.** A keychain
  entry is protected by the login session, platform key storage, and OS rate
  limiting. A container file can be attacked offline with no rate limit. Use a
  long passphrase; the enforced 12-character minimum counts characters
  (Unicode code points), not bytes, and is a floor, not a target. It applies
  when `export` seals a container; `import` opens any container whose
  passphrase it is given.
- **There is no revocation.** Deleting a secret from the keychain destroys it.
  A container that reached a backup, a cloud-sync folder, a git commit, or a
  chat message survives every later rotation, and env-vault cannot know it
  exists. After rotating a secret, destroy the containers that carried it.
- **Keep containers out of version control and synced folders.** Add the
  container path to `.gitignore` and prefer a location outside Dropbox,
  iCloud, OneDrive, and Time Machine coverage.
- **Memory wiping is best-effort.** Passphrases, derived keys, and decrypted
  values are overwritten as soon as they are no longer needed, but Go's garbage
  collector may have copied them, so this narrows the window rather than
  closing it.

Every entry must contain a Base64 string, which can encode zero bytes.
Missing, null or array values fail with `BUNDLE_INVALID` even during offline
verification. Re-export a malformed legacy container from its source.

Containers allow at most 16 MiB of ciphertext, including encoded values,
metadata and the authentication tag, and 24 MiB for the complete file. Export
refuses larger output with `BUNDLE_INVALID` before creating or replacing the
file, including with `--force`. Base64 encoding means the selected raw values
together must fit below 12 MiB. See [format and KDF bounds](../openspec/specs/secret-transfer/spec.md).

Containers are written with mode `0600` through a synced temporary sibling.
Without `--force`, publication atomically refuses an occupied destination,
including a file created while the passphrase prompt is open. With `--force`,
the complete temporary file replaces the destination. Symlinks and non-regular
targets are rejected. A filesystem that cannot safely publish without replacing
an existing file returns an error; export never falls back to an overwrite.

Import authenticates and decrypts the container before any keychain write.
It then checks backend identity. On Windows, entries that name
one credential through case variants of service or name are rejected with
`BUNDLE_INVALID`, regardless of conflict policy. Preflight failures write
nothing; failures during the later write phase can leave a partial import.
External concurrent changes are not excluded by the preflight.

Import checks every selected value against the smaller of 65536 bytes and a
positive backend limit before its first write, including under `--dry-run`.
An existing entry excluded by `--on-conflict skip` is not a selected write;
`overwrite` is. A valid older container, including one produced by v0.4.2,
can therefore be rejected with `SECRET_TOO_LARGE` when a selected value exceeds
the new limit. This intentionally narrows import acceptance; authentication,
encryption and the container encoding are unchanged. Export continues to
preserve older oversized values as authenticated ciphertext.

## Config

Config files store only profile mappings:

- secret name;
- target environment variable;
- required flag;
- optional profile description.

Config files are created with mode `0600` where applicable. Mutations reject a
config symlink and use a synced temporary sibling plus same-directory
replacement, so a checkout cannot redirect a profile mutation through
`.env-vault.yaml` and readers do not observe a truncated file. On Windows,
transient sharing/access violations on reads and replacement receive bounded
retries without deleting the prior config first.

The Windows coverage E2E pass injects one sharing violation before replacing an
existing regular test config. This path additionally requires the complete
insecure test-backend gate, the E2E child marker, and `GOCOVERDIR`; it cannot run
against a production keyring backend. Runtime coverage build-identity and
isolated store/config path checks prevent activation in a release-like binary,
and the hook does not alter public output. Supplying every request gate to an
uninstrumented binary fails closed with a config error instead of injecting or
silently ignoring the build-identity mismatch.

Profile create/add/remove also serialize their complete
load-mutate-validate-save sequence through a persistent adjacent lock file. The
lock is created with mode `0600` where POSIX modes apply, rejected when it is a
symlink or non-regular target, and intentionally retained after unlock to avoid
an inode-replacement race between cooperating processes. Waiting is bounded to
five seconds or the caller's earlier deadline; contention returns the structured
code `CONFIG_LOCKED`. Secret backend checks are performed before entering this
transaction, and dry runs do not create a config or lock file.

## Backend Assumptions

Production secret storage uses OS keychain-style backends through `github.com/99designs/keyring`: macOS Keychain, Linux Secret Service, Linux `pass`, KWallet, and Windows Credential Manager. `pass` requires the `pass` command and an initialized password store. Secret and service identifiers are validated as relative names before backend access; absolute, empty, `.` and `..` path components are rejected so `pass` operations remain below the `env-vault` prefix. Secret names may contain slashes. Service names may contain slashes on other backends, but are refused with `pass` because its single path cannot distinguish a service hierarchy from a secret-name hierarchy.

If `pass` is explicitly selected and unavailable, commands return structured error code `BACKEND_UNAVAILABLE` with remediation to install `pass` or use another supported OS keychain backend.

The production backend allowlist excludes plaintext file-style fallback. Production plaintext storage is forbidden; `keyring.FileBackend` and env files are not production fallback options.

Passwork is not implemented in this MVP and is deferred.

The insecure test backend is available only when all three gates are set:

- `ENV_VAULT_BACKEND=test`
- `ENV_VAULT_ALLOW_INSECURE_TEST_BACKEND=1`
- `ENV_VAULT_TEST_STORE=<absolute path under the system temporary directory>`

Use a private temporary directory. The store path must identify a regular
file or a new file beneath the temporary root. Symlinks below that root are
rejected, including a dangling store link. macOS can still resolve the system
alias from `/tmp` to `/private/tmp`. The test backend is never a production
fallback.

Tests and smoke checks generate ephemeral secret fixture values at runtime. Stable secret payload fixtures must not be committed to tests, scripts, docs, CI output, JSON/JSONL examples, or evidence bundles.

### macOS installation and Keychain access

Use Homebrew for release binaries on macOS 15+. They are not Developer ID
signed or notarized ([ADR 0009](adr/0009-no-code-signing-homebrew-only-macos-distribution.md)),
so `spctl --assess` rejects them. A browser download, or extraction from an
archive carrying Gatekeeper quarantine, can produce a binary macOS terminates
on launch. Homebrew does not attach quarantine.

`xattr -d com.apple.quarantine env-vault` is a manual local override after
verifying the release source and checksum; it does not replace signing or
notarization. env-vault never removes quarantine automatically, and manual
release downloads remain an unsupported installation path on macOS.

macOS asks for Keychain access the first time a given binary reads a stored
value: `exec`, `secret set --verify`, or `export`. Each Homebrew upgrade installs
a new binary, so access prompts return once per secret. After upgrading, run
each profile in a terminal and choose **Always Allow**:

```sh
env-vault exec dev -- true
```

Before requesting password data, env-vault checks the owning keychain of the
matched item. A locked keychain or a failed status check stops the read
with `BACKEND_UNAVAILABLE`. Unlock the affected keychain in Keychain Access
and retry only after outstanding dialogs have closed. The status check and
read share a deadline. An unlocked keychain can relock or require a separate
item approval. A timeout ends the CLI wait without cancelling a native dialog.

A non-interactive process such as a LaunchAgent may otherwise wait for an
unanswered prompt for up to two minutes and fail with `BACKEND_UNAVAILABLE`.
Denied access fails the same way. `secret check`, `secret list`,
`profile add --check-secret`, import conflict checks, and `doctor` only list
stored names and never read a value.

### Linux backend selection

Secret Service requires a compatible daemon and session. For `pass`, install
the command and initialize its password store; `ENV_VAULT_BACKEND=pass` selects
it explicitly. A slashed service never falls back to `pass`, because that
backend cannot distinguish `team/ci` + `tok` from `team` + `ci/tok`. An older
entry created with the first combination remains reachable with the second.

When pass is selected, env-vault checks that its directory exists and
recognizes a nonempty `.gpg-id` in the entry's directory or an ancestor up
to the store root. Listings also recognize stores initialized only within the
`env-vault` subtree. A nonempty `PASSWORD_STORE_KEY` selects recipients
directly. These metadata checks cannot confirm that GPG can use a recipient.

An existing pass file can match a differently cased name on a case-insensitive
volume. Import applies the conflict policy to that file and rejects a bundle
whose entries address the same destination. On macOS, pass import also
compares canonically equivalent Unicode spellings of service names, including
NFC and NFD, even on case-sensitive volumes. Original spellings are preserved
in the store, container and command output. Linux filesystems that distinguish
these spellings keep separate destinations. For new files, the case check
uses the macOS volume setting or alternate spellings of existing metadata
on other systems. If it cannot establish the case rule, it refuses the
ambiguous import. Use one case convention per password store and avoid
mixing mounts with different case rules inside it.

Secret Service collections are selected by an env-vault alias where supported,
otherwise by their exact collection label. KDE saves the alias on the next
write; GNOME does not support custom aliases. Existing collections keep their
records and encoding. Duplicate labels or a competing legacy path fail with
`BACKEND_UNAVAILABLE`, even if another collection has the requested label.
This includes some old KDE `_HH` name collisions, which are indistinguishable
from renamed GNOME collections through this metadata. Identify the intended
collection before resolving the conflict: on KDE, its explicit env-vault alias
can select it; for a renamed old GNOME collection, restore its original unique
service label in the keyring manager. No automatic migration is attempted.

For headless automation, use a CI secret manager or an explicitly supported
backend with its required session; plaintext config is never a fallback.

### Windows Credential Manager

Values are limited to 2560 bytes. Secret names are case-insensitive:
`secret set TOKEN` over `token` reports `overwritten`, with a record ID based on
the spelling supplied. Listings compare the service with the same native
case-insensitive rule. Export and its dry run select each service once,
keeping the first spelling across both flags after the implicit `env-vault`.
Oversized writes return `SECRET_TOO_LARGE`. Import
checks every value it will write before its first write.

Import also rejects entries that address the same complete Windows credential
through case variants of service or name. This is independent of the selected
conflict policy; see [transfer containers](#transfer-containers).

## Known Limitations

- [Child output masking](#child-output) only reduces accidental disclosure.
- The 64 KiB write bound is practical headroom below common per-string OS
  limits, not a guarantee that a command can launch. Environment names,
  arguments and all injected values also count toward platform limits. A
  start failure caused by `E2BIG` remains `RUNTIME_ERROR`, exit `1`, with message
  `Unable to start command` and remediation to reduce the size or number of
  secrets. Existing larger values and many individually valid values can
  still encounter these per-string or aggregate limits.
- On Linux, process environment variables may be visible to the same user through `/proc` in some environments.
- OS keychain availability depends on the platform session and keyring daemon.
  Every backend call gives up after two minutes, so a system prompt that nobody
  answers, such as a macOS Keychain prompt shown to a LaunchAgent after an
  upgrade or a locked Secret Service collection, fails with
  `BACKEND_UNAVAILABLE` instead of blocking forever. A record the backend lists
  but refuses to return, for example after a denied Keychain prompt, also fails
  with `BACKEND_UNAVAILABLE` and is never treated as a missing secret. A
  timed-out write may still complete afterwards when the backend helper, such
  as `pass` or `gpg`, keeps running; check with `secret check` before retrying.
- In the [v1.0.1 login-session check](e2e.md#isolated-macos-login-keychain-check-2026-12-20),
  an already locked keychain caused an immediate refusal with no prompt.
  After manual unlock and one-time approval, a fresh `exec` succeeded.
  An item can still require approval or the keychain can relock after the
  status check. A timeout cannot guarantee that macOS dismisses an existing
  dialog. In the [v0.4.5 check](e2e.md#locked-macos-login-session-follow-up-2026-10-03),
  a dialog remained after timeout and reappeared after Cancel.
- Any process or principal with write access through ownership, group mode, or
  ACLs can replace a parent directory, lock path, or temporary filename during
  a checked filesystem operation. This remains outside the cooperative
  transaction guarantee. Keep config directories non-writable by untrusted
  principals and processes.
- env-vault does not rotate credentials by itself.

## Bug Reports

Do not include secret values in bug reports, terminal transcripts, screenshots, logs, or reproduction data. Include command names, structured error codes, platform, keychain backend notes, and redacted config mappings only.

Follow [SECURITY.md](../SECURITY.md#reporting-a-vulnerability): use GitHub private
vulnerability reporting when available, or contact the maintainer privately
before sharing reproduction details. Never publish secret-bearing evidence.
