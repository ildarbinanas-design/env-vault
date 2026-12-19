# Tasks

## 1. CI diagnostics

- [x] 1.1 Keep smoke output private and reject scanner errors. Verify with TestBackendSmokeOutputScan and describe the failure behavior in docs/e2e.md.
- [x] 1.2 Upload only a verified E2E directory. Exercise both unsafe and complete failure reports in runner tests and document the upload condition in docs/e2e.md.

## 2. Release checks

- [x] 2.1 Check each canonical sidecar during packaging and published verification. Test swapped and duplicate records and document recovery in RELEASING.md.
- [x] 2.2 Verify tap state and guard auto-merge. Exercise ambiguous lookups, mismatched base and changed head with fake gh and document restart behavior in RELEASING.md.

## 3. Build dependencies

- [x] 3.1 Pin Go 1.26.12, require native vulnerability scans, test the workflow conditions and update CONTRIBUTING.md.
- [x] 3.2 Generate and validate distributed notices, check native build metadata before upload and document regeneration.
