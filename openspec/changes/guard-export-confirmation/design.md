# Design

## Context

The terminal maps CR to LF before the line editor sees the bytes. Export
shares one hidden terminal session between both entries.

## Decisions

Preserve the distinction between CR and LF for the pair and recognize the
second byte of CRLF at the next read. This avoids reading ahead or waiting
for another key after a standalone CR. On error, use the same OS-specific
flush and restore as an interrupted prompt. Leave single-line reads alone.

## Risks / Trade-offs

Discarding queued input on error can also drop unrelated typeahead.
Only bytes that have already reached the terminal can be discarded.
