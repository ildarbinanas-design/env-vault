# Proposal

## Why

A disposable value reached both child output streams intact on v0.5.0.
The owner wants accidental disclosure in terminal and CI logs prevented
without remembering a flag on each run.

## What Changes

- **BREAKING** Mask injected values and their common Base64, hex and URL
  representations on child stdout and stderr by default. Provide `exec --no-mask` for direct, byte-preserving streams.
- Document migration for binary, interactive and structured output consumers.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `exec` — child output and the explicit opt-out.

## Impact

Changes CLI and runner behavior on all platforms. Keep storage, metadata,
signals and exit codes. Token reminders and agent operations stay deferred.
