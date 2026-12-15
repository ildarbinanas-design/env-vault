# Proposal

## Why

A locked Keychain prompt survived a timed-out read in the owner's session.
A padded service selected its unpadded neighbour in an isolated export.
The owner also needs a single profile report, offline transfer verification
and shell completion without opening a store. Encoded forms of disposable
values currently escape the general E2E output checks.

## What Changes

- Check the owning macOS keychain before a native value read. Document
  the remaining separate-session acceptance check.
- Preserve exact service identity across export and add offline verification.
- Add metadata-only profile diagnostics and profile completion. Install shell
  scripts with Homebrew through the generator and matching tap checks.
- Extend leak regression checks without modifying child streams.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `secret-storage` — locked macOS reads.
- `secret-transfer` — service selection and verification.
- `cli-output` — doctor reports and completion.
- `homebrew-distribution` — generated completion scripts and template compatibility.

## Impact

Affects the CLI, macOS adapter, E2E checks and distribution template.
Keep YAML v1, bundle v1, allowed backends and exec stream semantics.
The tap checker must accept the new template before release. Both changes
touch owner-reserved paths. No release is requested.
