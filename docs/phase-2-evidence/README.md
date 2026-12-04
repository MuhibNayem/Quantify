# Phase 2 Evidence

These are raw command transcripts captured on 2026-10-31 against the working
tree. They contain statuses and test names only; no passwords, tokens, or
customer data are recorded.

| Artifact | Command | Result |
| :--- | :--- | :--- |
| [acceptance.log](./acceptance.log) | `bash scripts/phase2-acceptance.sh` | all live checks PASS; exit 0 |
| [unit-tests.log](./unit-tests.log) | `go test -v ./internal/oidc ./internal/services ./internal/middleware ./internal/auth ./internal/router` | PASS; exit 0 |
| [make-check.log](./make-check.log) | `make check` | PASS; exit 0; OpenAPI sync and secret scan green |
| [build-and-gates.log](./build-and-gates.log) | `go build`, `pnpm run check`, `pnpm run build`, Helm lint, Compose config | all exit 0 |

The live script starts the local Compose stack with an internal Keycloak issuer,
creates isolated `phase2acc-*` identities, exercises the app-owned login and
session flow, administrator reset, Keycloak Bearer validation, a JIT-only
Bearer user proving profile enrichment and role mapping, ID-token rejection,
legacy-route absence, CRM provisioning/deletion, and encrypted Redis session
storage. It removes the test identities and stops the stack on exit.

The scope and requirement-to-test mapping are in
[phase-2-scope.md](../phase-2-scope.md). The implementation record is in
[phase-2-readiness.md](../phase-2-readiness.md).
