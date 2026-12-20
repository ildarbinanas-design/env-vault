# Open questions

The [specifications](specs/) describe current behavior. This review of the
October baseline preserves the original issue numbers for the [backlog](../backlog.md).
A question can concern intentional behavior. Change contracts through a proposal
and delta specs. Close a question here when the behavior is resolved or accepted.

## Next fixes

- **#10 Failure after a successful operation.** A strict `--output` failure
    returns `RUNTIME_ERROR` (exit 1) with a generic retry hint. A mutation can
    already have taken effect. Explain the two outcomes separately and preserve
    the existing exit code and the special treatment of completed children.
- **#11 Executable lookup comes too late.** An empty command already fails before
    store access. A missing or non-executable program is still checked after
    resolution, which can prompt for a secret. Check it after validating the
    invocation and config, before contacting the store, including on dry runs.

## Product behavior

- **#1 Profile names in terminals.** Any nonempty name is accepted.
   Completion filters unsafe names and `doctor --profile` quotes them.
   Creation and display can still emit literal control characters. How should
   human output handle existing names and what should new names permit?
- **#2 Repeated addition.** An identical `profile add` leaves the file unchanged
   but reports an addition. Should human and structured output distinguish it?
- **#3 Removal.** Adding compares environment targets without regard to case.
   Removal compares exactly and returns `CONFIG_INVALID` (exit 5) for a
   missing mapping. Which matching and error rules should apply?
- **#4 Optional mappings.** Only YAML can set `required: false`. Is there a
   recurring need to create optional mappings from the CLI?
- **#5 JSONL help.** Both machine modes intentionally emit a single envelope
   when a result is printed. The help promises events. Clarify that wording.
- **#6 Transfer summaries.** `import --verify-only` already reports version and
   count. Ordinary export, import and their dry runs print `ok`. Which safe
   counts would help distinguish planned, skipped and completed work?
- **#7 Backend checks on dry runs.** `secret set` validates the backend selection
   and test gate. `secret delete` checks the name, service and confirmation
   without opening the backend.
   Should both validate the selection without contacting a production store?
- **#8 Custom services.** Transfer supports exact selection. Profile checks,
   `exec` and `secret list` still use the default service. Is there a use
   case for a service selector in the profile format?
- **#9 Unsupported backend.** Plain `doctor` labels an invalid selection
   `keyring` and returns a warning with exit 0. For an existing profile,
   `doctor --profile` reports unavailability with exit 4 but uses the same
   label. How should the report distinguish an unsupported selection?
- **#12 Windows interrupts.** The console can deliver Ctrl+C to both processes.
    The runner also attempts to forward the interrupt. Verify console behavior
    in a native test before deciding whether to remove that call.

## Release and distribution

- **#13 Linux arm64 coverage.** The release matrix covers the Linux arm64 binary.
    The [tap installation matrix](https://github.com/ildarbinanas-design/homebrew-tap/blob/main/.github/workflows/test-formula.yml)
    exercises Linux x86_64 and both macOS architectures. Is a Linux arm64
    Homebrew runner available at a proportionate cost?
- **#14 Authorization wording.** [RELEASING.md](../RELEASING.md) mentions two
    maintainers. [AGENTS.md](../AGENTS.md) reserves release authorization for
    the owner. Align the wording without widening agent permissions.
- **#15 Test paths in release binaries.** The insecure backend and config-save
    test hook are gated at runtime. Removing them at build time would break
    parity between E2E and distributed binaries. Revisit if the gates prove
    insufficient.

## Confirmed on 2026-12-20

- **#16 External checks.** GitHub's CodeQL default setup supplies
    `Analyze (go)` and `Analyze (actions)`. Both remain required on `main`
    and are tracked in [external settings](../docs/release-external-settings.md).
    A duplicate workflow is unnecessary.
