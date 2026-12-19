# Proposal

## Why

Local reproductions showed that a failed scan can let backend diagnostics
through, and a failed lookup can trigger a tap write. CI also uploads reports
after an interrupted check and trusts filenames supplied by checksum files.

## What Changes

- Keep backend output private and require a successful scan.
- Upload only the E2E directory that passed the final checks.
- Verify each archive against its own canonical checksum record.
- Check tap state, pull request identity and commit before auto-merge.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `release-process` gains explicit checks for diagnostics, checksums and tap recovery.

## Impact

Changes affect CI scripts, the E2E runner, release workflow, tests and
operator documentation. CLI behavior, repository permissions and release
authorization stay unchanged.
