# Tasks

## 1. Guard value reads and transfer selection

- [x] 1.1 Add an owning-keychain lock check with isolated failure, timeout and retry coverage. Record residual GUI acceptance in docs/e2e.md.
- [x] 1.2 Prevent padded service substitution and exercise exact names through a transfer round trip.

## 2. Profile, verification, leak and completion checks

- [x] 2.1 Implement metadata-only doctor --profile reports and verify blocking, advisory and unknown outcomes.
- [x] 2.2 Verify containers without backend access and test conflicts, authentication, gates and summary output.
- [x] 2.3 Extend E2E leak checks for encoded disposable data and verify redaction without printing matches.
- [x] 2.4 Add safe profile completions and test shell generation. Coordinate the generator, tap templates and pin checks.

## 3. Delivery and manual acceptance

- [x] 3.1 Sync specifications and user documentation, run relevant checks and obtain independent review.
- [ ] 3.2 In a separate macOS test session, confirm locked refusal, absence of recurring dialogs and successful exec after recovery without touching the owner's login keychain.
