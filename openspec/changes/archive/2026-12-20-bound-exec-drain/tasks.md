# Tasks

## 1. Invocation and diagnostics

- [x] 1.1 Reject an empty command before opening the store and test both normal and dry runs.
- [x] 1.2 Check effective Unix execute access and verify exit 126 for a file executable only by others.
- [x] 1.3 Protect metadata diagnostics and test child exits and signal death with a closed stderr pipe.

## 2. Output drain

- [x] 2.1 Bound post-exit copies and verify status, metadata and cancellation with stalled pipes.
- [x] 2.2 Document the deadline and exit behavior in the guide, design and exec spec, then validate the specs.
- [x] 2.3 Preserve diagnostics on writable streams after an interrupted drain. Verify split and closed pipes, JSON output and all active deltas.
- [x] 2.4 Report a metadata failure once on available stderr after a stalled drain or a failed JSON result. Test closed, inherited and blocked pipes.
