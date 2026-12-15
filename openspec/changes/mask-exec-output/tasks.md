# Tasks

## 1. Safe child output

- [x] 1.1 Implement bounded byte matching and test splits, overlaps, short values, binary data and write failures.
- [x] 1.2 Wire both streams and the raw opt-out through exec. Test CLI, status, metadata and child output with disposable inputs.

## 2. Compatibility

- [x] 2.1 Update the exec specification, migration guide and security limits. Validate specs and run the binary E2E suite.

## 3. Encoded values and stream failures

- [x] 3.1 Cover exact Base64, hex and URL forms, case preservation, interruption and child-visible environment values in code and tests.
- [x] 3.2 Verify the documented examples, measured streaming behavior and compatibility on the updated binary.
