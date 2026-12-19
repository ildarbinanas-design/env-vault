# Design

## Context

The same backend smoke script runs in candidate CI and release builds.
Published releases are immutable. See [the proposal](proposal.md).

## Goals / Non-Goals

Preserve useful failure evidence, checks on all targets and restartability.
Keep the existing release authorization, runners, credentials and archive format.

## Decisions

- Check both ends of the smoke scan pipeline. Printing raw excerpts after
  a negative search can still disclose partial values.
- Emit a single verified E2E path after final checks. Requiring a passing
  suite would discard diagnostics for ordinary test failures.
- Compare complete checksum records before publication and after download.
  A short inline comparison keeps the post-publication job checkout-free.
- Use successful list queries for tap recovery. Error text from a failed
  lookup cannot prove absence. Check exact refs and guard the merge by SHA.

## Risks / Trade-offs

Ambiguous responses stop the release job. Inspect the remote state before
resuming failed jobs in the same run as described in RELEASING.md.
An unresolved scan leaves the job status and fixed diagnostics available.

## Migration Plan

Review the workflow in a pull request. The owner merges it after checks.
Correct any regression through a follow-up pull request, leaving previously
published assets and historical workflow artifacts untouched.
