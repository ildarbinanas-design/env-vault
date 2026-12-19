# Proposal

## Why

A stalled log reader kept masked `exec` alive on macOS after its child exited.
Even SIGTERM failed to return control to the caller.

## What Changes

- Bound the wait for filtered output after the direct child exits and allow
  interruption during that wait.
- Include final terminal writes in the limit and report interrupted output
  on the appropriate stream if available.
- Keep a failed child's status and report incomplete output after a successful
  child as a stream error. Preserve file metadata where possible.
- Enforce existing guarantees for empty commands, Unix execute permissions
  and failed metadata diagnostics.

## Capabilities

### Modified Capabilities

- `exec` gains a time limit on draining masked streams.

## Impact

The CLI, runner, regression tests and user guide change. Existing flags,
direct output, secret storage and dependencies stay unchanged.
