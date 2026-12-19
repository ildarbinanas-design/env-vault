# Tasks

## 1. CI diagnostics

- [x] 1.1 Keep smoke output private and reject scanner errors. Verify with TestBackendSmokeOutputScan and describe the failure behavior in docs/e2e.md.
- [x] 1.2 Upload only a verified E2E directory. Exercise both unsafe and complete failure reports in runner tests and document the upload condition in docs/e2e.md.

## 2. Release checks

- [x] 2.1 Check each canonical sidecar during packaging and published verification. Test swapped and duplicate records and document recovery in RELEASING.md.
- [ ] 2.2 Verify tap state and guard auto-merge. Exercise ambiguous lookups, mismatched base and changed head with fake gh and document restart behavior in RELEASING.md.
