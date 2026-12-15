# Design

## Context

The runner passes inherited handles to a trusted child. A child can accidentally
include its environment in diagnostics. Opt-in filtering leaves that exposure
in every invocation that omits the switch.

## Goals / Non-Goals

Mask the exact bytes injected by the resolver in either output stream.
Preserve stdin, termination, metadata and unrelated bytes. The child remains
trusted. Encodings, file writes and deliberate disclosure are outside scope.

## Decisions

Use the values already read during resolution. Track partial matches across
writes independently for each stream. Release unrelated output promptly,
coalesce overlaps and flush remaining bytes before reporting the result.
Line-based replacement would miss multiline values and delay progress output.
Keep a direct path for raw mode and invocations without injected values.

## Risks / Trade-offs

Pipes affect terminal detection. Matching can change binary or structured data
and delay a suffix that looks like a secret prefix. Existing consumers that
need raw output must explicitly use `--no-mask` with a trusted child.
