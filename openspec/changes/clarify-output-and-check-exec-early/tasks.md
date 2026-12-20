# Tasks

## 1. Strict metadata failures

- [x] 1.1 Distinguish a failed metadata write after success in the renderer. Verify the original cause, one diagnostic and no second publication in output tests.
- [x] 1.2 Cover durable changes, command identifiers, existing failures and completed child status in CLI and binary tests. Update the CLI output contract and README.

## 2. Executable validation

- [x] 2.1 Check executable availability after mapping validation and before selecting a backend. Cover ordering, dry runs, invalid paths and the launch-time recheck in CLI and runner tests. Update the exec contract and user guide.

## 3. Integration

- [x] 3.1 Reconcile the backlog and question numbers. Run strict OpenSpec validation, Go tests with race detection, smoke and binary E2E checks.
