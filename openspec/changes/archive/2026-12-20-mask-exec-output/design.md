# Design

## Context

The runner passes inherited handles to a trusted child. A child can accidentally
include its environment in diagnostics. Opt-in filtering leaves that exposure
in every invocation that omits the switch.

## Goals / Non-Goals

Mask literal values and a finite set of reversible encodings in either stream.
Preserve stdin, termination, metadata and unrelated bytes. The child remains
trusted. Arbitrary transformations, files and deliberate disclosure stay outside scope.

## Decisions

Use the values already read during resolution. Generate and deduplicate
representations once. Keep ordinary letter case when varying percent escapes.
Use the actual child-visible representation on Windows as well. Track partial matches across
writes independently for each stream. Release unrelated output promptly,
coalesce overlaps and flush remaining bytes before reporting the result.
Discard an unresolved suffix on a read failure. A closed destination must
not terminate the parent before it can observe the child status.
Line-based replacement would miss multiline values and delay progress output.
Keep a direct path for raw mode and invocations without injected values.

## Risks / Trade-offs

Pipes affect terminal detection. Matching can change binary or structured data
and delay a suffix that looks like a secret prefix. Existing consumers that
need raw output must explicitly use `--no-mask` with a trusted child.
