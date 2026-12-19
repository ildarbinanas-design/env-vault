# Spec Delta

## ADDED Requirements

### Requirement: Bounded wait for filtered output

After the direct child exits, the CLI SHALL allow up to five seconds for
both masked streams together. A handled termination signal during the wait
SHALL end it early. If copying is incomplete, the CLI SHALL preserve child
failure or report `RUNTIME_ERROR` (exit 1) after child success. It SHALL
still attempt requested file metadata and SHALL NOT retry stalled child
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

### Requirement: Bounded CLI result reporting

After child exit, the CLI SHALL share the five-second wait with final
terminal writes, excluding time spent publishing file metadata. After
interruption or timeout, it SHALL allow up to 50 ms per destination for
final diagnostics. Metadata failures SHALL produce at most one warning.
Failure of an optional warning SHALL NOT suppress a writable machine result
or change the child's status. A stalled success envelope SHALL cause
`RUNTIME_ERROR` (exit 1).

#### Scenario: Stalled stdout with working stderr

- **WHEN** a successful child leaves masked stdout blocked and stderr remains writable
- **THEN** the CLI reports the error code, message and remediation on stderr even without `--output`

#### Scenario: Inherited pipe without output

- **WHEN** a background descendant holds a pipe open after child success and JSON stdout is writable
- **THEN** the CLI writes a `RUNTIME_ERROR` envelope and exits 1 after the drain expires

#### Scenario: Final diagnostic cannot be delivered

- **WHEN** a child exits 7, metadata publication fails and `--verbose` stderr stalls
- **THEN** the CLI stops waiting within the shared terminal budget and exits 7

#### Scenario: Silent child with stalled machine result

- **WHEN** a silent child succeeds but stdout cannot accept the JSON success result
- **THEN** the CLI exits 1 and records `RUNTIME_ERROR` in the requested writable metadata file

#### Scenario: Metadata and terminal output both fail

- **WHEN** metadata publication fails with `--verbose`, stdout is blocked or closed and stderr is writable
- **THEN** stderr receives exactly one `OUTPUT_WRITE_FAILED` line even if the CLI also tries to publish an error record
