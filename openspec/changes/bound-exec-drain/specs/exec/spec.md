# Spec Delta

## ADDED Requirements

### Requirement: Bounded wait for filtered output

After the direct child exits, the CLI SHALL allow up to five seconds for
both masked streams together. A handled termination signal during the wait
SHALL end it early. If copying is incomplete, the CLI SHALL preserve child
failure or report `RUNTIME_ERROR` (exit 1) after child success. It SHALL
still attempt requested file metadata and SHALL NOT retry blocked terminal
output. This limit SHALL NOT restrict the child's runtime.

#### Scenario: Log reader stops consuming

- **WHEN** a reader keeps stdout open without reading, filtered output blocks and the child exits 7
- **THEN** the CLI stops waiting after five seconds, records `COMMAND_FAILED` if requested and exits 7

#### Scenario: Interrupted drain after successful command

- **WHEN** the child has exited 0, masked stderr is stalled and the CLI receives SIGTERM on Unix
- **THEN** the CLI ends the wait, records `RUNTIME_ERROR` if requested and exits 1

#### Scenario: Slow command with working output

- **WHEN** a child runs longer than five seconds and then exits 0 with both streams drained
- **THEN** the CLI exits 0 and preserves all output subject to masking
