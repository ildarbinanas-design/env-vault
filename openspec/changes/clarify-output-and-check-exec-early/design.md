# Design

## Context

The strict renderer publishes metadata before printing a successful result.
At this point a write may already have completed. The CLI currently turns
a publication error into a generic runtime failure and attempts another
publication. Executable validation currently follows secret resolution.

## Goals / Non-Goals

Preserve status codes, the shape of the result, existing command failures
and the handling of completed children. Keep credential data out of errors.
This change provides no rollback and makes no guarantee about whether a path
can be executed later.

## Decisions

- Distinguish a failed strict publication at the point where it occurs.
  Preserve the underlying error for one verbose diagnostic. Print the
  structured error to the terminal without a second publication, which could
  succeed and replace a file with a misleading failure. An unconditional
  success would hide the failure from scripts expecting metadata.
- Validate the invocation, config and combined mapping targets first.
  Then check the executable before store construction, including during
  dry runs. Checking only at launch can prompt for credentials unnecessarily.
  Environment collisions stay in the resolver after the early command check.
- Keep the existing check immediately before a real launch. Executables may
  change during a prompt. Reuse the current platform-specific checks.

## Risks / Trade-offs

- Multiple errors can coexist. Test their precedence with an invalid backend
  and a store that fails the test on access.
- A failure writing ordinary stdout is distinct from a metadata failure.
  Test the two paths separately, including the completed-child exception.

## Migration Plan

Document the diagnostic and precedence changes with the release. A revert
requires no data migration. Consumers should check the command outcome and
metadata destination before deciding whether another operation is needed.
