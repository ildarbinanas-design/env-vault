# Proposal

## Why

A strict metadata failure can advise repeating a mutation that already succeeded.
An invalid executable can trigger a needless credential request, even though
the child cannot start.

## What Changes

- Separate successful operation status from a failed `--output` write in the
  error and remediation. Preserve exit 1, `RUNTIME_ERROR` and completed child
  status. Identify the operation that produced the result.
- Validate the executable after argument, profile and mapping validation,
  before store access. Give exits 126 and 127 priority over backend, secret
  and inherited environment errors in normal and dry runs.
- Keep the launch-time check and cover both precedence and failure reporting.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `cli-output` — report a failed metadata write after a successful operation.
- `exec` — reject an unusable command before store selection or access.

## Impact

Changes CLI diagnostics and the error selected for simultaneous failures.
Consumers that check error text, command identifiers or precedence may observe
a difference. No new flags, exit codes, dependencies or stored formats.
