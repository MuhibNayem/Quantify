# Phase 9 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-11-01
- Scope: [phase-9-scope.md](./phase-9-scope.md)
- Evidence: [phase-9-evidence/](./phase-9-evidence/)
- Production change: none. Local Compose and a disposable Postgres migration target were used.

## Delivered

- Migration `0018_accounting_periods` with accounting periods, `finance.manage`
  permission, and Admin/Manager grants.
- Period lifecycle API and the posting guard in every ledger write. Entries in
  a closed period are rejected before persistence.
- Manual balanced journal entries with double-entry validation, audit, and
  period locking.
- Journal audit feed with date, source, account, and pagination filters.
- Chart-of-accounts read endpoint and Finance Periods UI.
- Existing PO/return approval controls remain in place.

## Live evidence

`docs/phase-9-evidence/financial-controls-live.log`:

```text
PASS accounting-period-created
PASS manual-journal-posted
PASS accounting-period-closed
PASS posting-blocked-in-closed-period
PASS posting-restored-after-reopen
PASS journal-audit-feed
FINANCIAL_CONTROLS_ACCEPTANCE=PASS
EXIT_FINANCIAL_CONTROLS_ACCEPTANCE=0
```

`docs/phase-9-evidence/migration-check.log` records migration up/down/up
reaching version 18 with `EXIT_MIGRATIONS=0`.

## Residual risks

- No bank-feed reconciliation or dual-approval escalation for manual journals.
- Period close does not calculate tax filings or statutory reports.
- Posting guard is date-based; timezone boundaries follow the stored timestamps.
- Staging/production cutover remains with the owner.
