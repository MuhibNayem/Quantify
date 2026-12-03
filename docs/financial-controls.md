# Financial Controls

Phase 9 adds accounting-period locks, a controlled manual journal-entry path,
and a journal audit feed.

## Accounting periods

An `AccountingPeriod` is an inclusive date range with `OPEN` or `CLOSED`
status. Every `LedgerService.Post` checks the entry date against periods before
persisting:

- No period configured: postings remain allowed (backward-compatible bootstrap).
- Matching `OPEN` period: posting allowed.
- Matching `CLOSED` period: posting rejected.
- Overlapping periods are rejected at creation.

Closing and reopening are recorded in `audit_logs`; closed periods require the
`finance.manage` permission to reopen.

```text
GET  /api/v1/finance/periods
POST /api/v1/finance/periods
POST /api/v1/finance/periods/{id}/close
POST /api/v1/finance/periods/{id}/reopen
```

## Manual journal entries

`POST /api/v1/finance/journal-entries` accepts a balanced entry with at least
two lines. The same double-entry and period-lock checks as system postings
apply, and an audit row (`MANUAL_JOURNAL_POST`) is written.

```json
{
  "date": "2026-11-01T12:00:00Z",
  "reference": "JE-OPENING",
  "description": "Opening adjustment",
  "lines": [
    { "accountId": 1, "debit": 25, "description": "Cash" },
    { "accountId": 6, "credit": 25, "description": "Revenue" }
  ]
}
```

`GET /api/v1/finance/journal-entries` supports date range, source type, account,
page, and limit filters with account lines preloaded.

## Permissions and approvals

- `reports.financial`: view finance, periods, accounts, and journal feed.
- `finance.manage`: create/close/reopen periods and post manual entries; seeded
  for Admin and Manager, with migration 0018 grants for existing installations.
- Existing purchase-order and return approval controls remain in force for
  operational high-value actions.

## UI

The Finance page has a Periods tab for listing, creating, closing, and
reopening accounting periods. The existing statements and AR/AP tabs are
unchanged.

## Out of scope

- Bank-feed reconciliation and bank account statements.
- Dual-approval escalation for manual journals.
- Tax return generation/filing.
