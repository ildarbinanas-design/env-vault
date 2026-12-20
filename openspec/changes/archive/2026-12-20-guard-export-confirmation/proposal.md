# Proposal

## Why

A rejected export can leave a pasted confirmation available to the calling
shell. A CRLF paste can also reject two identical entries as mismatched.

## What Changes

- Recognize CRLF between the two hidden entries on macOS and Linux.
- Discard queued confirmation input on failure before restoring echo.
- Check the next terminal reader with disposable input.

## Capabilities

### Modified Capabilities

- `secret-transfer` covers the paired terminal prompts.

## Impact

Only interactive export on macOS and Linux changes. Single-line secret input,
import, test-backend stdin and the v1 container stay compatible.
