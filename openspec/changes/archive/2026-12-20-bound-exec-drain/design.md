# Design

## Context

`os/exec.Cmd.WaitDelay` closes the child pipes, then waits for the copy
goroutines. A blocked downstream write can still hold them indefinitely.

## Goals / Non-Goals

Limit the wait after child exit. Leave signal forwarding during execution,
direct streams and inherited descriptor flags unchanged.

## Decisions

Own the filtered pipes so the runner observes the child's result independently
of copying. Give both copies one deadline. Discard unresolved prefixes on
interruption. Preserve synchronous file metadata and spend only the remaining
time on terminal writes. Buffer stderr diagnostics until after the stdout
result so an optional warning cannot suppress it. Give each stream up to
50 ms for its first diagnostic after the deadline. Warn once even if a
failed machine result causes another failed metadata publication.
Each pending OS write owns its bytes and SIGPIPE stays handled until exit.

Changing blocking mode on a duplicate descriptor can affect the caller.
Only the exiting CLI can safely abandon a blocked OS write. In-process
callers must join their writers before returning.

## Risks / Trade-offs

A slow reader can lose trailing output. Report a stream error when the command
otherwise succeeded and retain an existing child failure. Check both cases
with real pipes.
