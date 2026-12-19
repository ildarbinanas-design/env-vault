# Proposal

## Why

Local reproductions showed that a failed scan can let backend diagnostics
through, and a failed lookup can trigger a tap write. CI also uploads reports
after an interrupted check and trusts filenames supplied by checksum files.
The Linux vulnerability scan misses platform-specific code, and the direct
dependency table omits license texts and transitive modules in the binaries.

## What Changes

- Keep backend output private and require a successful scan.
- Upload only the E2E directory that passed the final checks.
- Verify each archive against its own canonical checksum record.
- Check tap state, pull request identity and commit before auto-merge.
- Update both modules to Go 1.26.12 and run source scans on all three systems.
- Include generated license texts and match them to each native binary.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `release-process` gains checks for diagnostics, checksums, tap recovery,
  native scans and distributed license texts.

## Impact

Changes affect CI scripts, the E2E runner, release workflow, tests and
operator documentation. CLI behavior, repository permissions and release
authorization stay unchanged.
