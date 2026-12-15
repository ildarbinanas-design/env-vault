# Spec Delta

## ADDED Requirements

### Requirement: Locked macOS Keychain reads

Before requesting native macOS password data, env-vault SHALL check the
lock status of the matching item's keychain using metadata only. A locked
keychain or failed status check SHALL fail closed with BACKEND_UNAVAILABLE
(exit 4), without requesting data, attempting unlock, retrying or launching a
child. Missing items retain the ordinary missing/refusal distinction. The
probe and data request SHALL share a bounded deadline. An unlocked item
MAY still require normal access approval. A timeout does not ensure dismissal
of an already displayed system dialog.

#### Scenario: Locked item and subsequent recovery

- **WHEN** a mapped item belongs to a locked keychain
- **THEN** exec returns exit 4 before the value read, including for optional mappings
- **AND** a later independent invocation after unlocking checks status again and may launch the child on success
