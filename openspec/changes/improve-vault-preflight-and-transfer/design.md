# Design

## Context

The Keychain adapter can stop waiting without cancelling the system dialog.
The search list may contain multiple keychains. Export currently trims
service names which are otherwise valid. The existing diagnostic reports
config presence and lists metadata, but stops short of checking a profile.

## Goals / Non-Goals

Preserve the single-user model, v1 formats and child process contract.
Avoid automatic unlock, fallback storage, global UI changes, real credentials,
release publication or implicit retries.

## Decisions

- Check the matching item's owning keychain instead of the default. Keep
  ACL prompts on unlocked reads. Bound the probe and read together.
- Retain the spaced comma separator for lists and reject ambiguous boundary
  whitespace. Offer a literal repeatable selector for full service identity.
- Reuse authenticated bundle parsing, return a summary before target checks.
- Use the selected config and backend metadata semantics. Prefer the
  unavailable status over inferred missing entries. Keep ordinary doctor intact.
- Use existing Cobra generators, filter untrusted suggestions, and retain
  frozen tap templates for all published versions.
- Search for reversible encodings in disposable test outputs and reports;
  keep values and their encodings out of diagnostics.

## Risks / Trade-offs

The keychain can relock between checks. A successful test double cannot
prove native GUI recovery. Confirm separately on a disposable account.
An authenticated file does not establish that its contents match intent.
A list delimiter has syntax, so literal names need the exact flag.
An owner must merge the tap checker before any release using the generator.
