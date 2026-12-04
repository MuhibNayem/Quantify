# Phase 9 Scope and Acceptance

- Phase: 9 — Financial controls
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-9-evidence/](./phase-9-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Accounting period lifecycle | `AccountingPeriod` Open/Closed, create/list/close/reopen | live API |
| Posting lock | `LedgerService.Post` rejects entries in closed periods | live and integration test |
| Overlap prevention | Period creation rejects overlapping ranges | unit test |
| Manual journal entries | Balanced, audited `MANUAL` entries via API | live API |
| Journal audit feed | Filter by date/source/account with pagination | live API |
| Chart of accounts API | Read-only account list for reconciliation and controls | live API |
| Permissions | `finance.manage` for close/reopen/manual posting | migration/seed |
| UI | Finance Periods tab with create/close/reopen | Svelte check/build |
| Existing approvals | PO and return approval controls remain enforced | existing tests |

## Out of scope

- Bank-feed import/reconciliation statements.
- Dual-approval workflow for manual journals.
- Tax filing and statutory report generation.
- Staging/production deployment; the owner handles infrastructure after all
  phases.

## Reproduce

```bash
cd backend && go test ./... && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack and Keycloak credentials:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase9-financial-controls-acceptance.sh
```
