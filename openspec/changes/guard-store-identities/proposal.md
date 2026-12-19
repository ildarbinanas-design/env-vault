# Proposal

## Why

With a disposable pass stub on a case-insensitive volume, import attempted a
forced write for both fail and skip. An absent password store also looked empty.
A model of Windows credential identity exposed a second transfer risk when two
service spellings selected the same record.

## What Changes

- Check pass initialization and use the destination's file identity in preflight.
- Catch macOS pass collisions between composed and decomposed service names,
  even on case-sensitive volumes.
- Prevent a Windows export from selecting the same service through case aliases.
- Cover the affected dry runs and publish the platform differences.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `secret-storage` defines pass readiness and existing file recognition.
- `secret-transfer` covers import collisions and Windows export selection.

## Impact

The keyring adapter and transfer commands change. Existing container encoding,
encrypted storage, conflict flags and exit codes remain in use.
