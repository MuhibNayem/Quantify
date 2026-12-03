# Phase 4 Evidence

Raw artifacts captured on 2026-10-31 against the local Docker stack.

| Artifact | Content |
| :--- | :--- |
| [playwright.log](./playwright.log) | Auth, navigation, expiry, token-storage, logout, and role E2E tests; 21 passed |
| [ai-live.log](./ai-live.log) | Live Keycloak client-credentials token, audience/roles, least-privilege API checks |
| [ai-unit.log](./ai-unit.log) | Mocked client-credentials refresh, Bearer header, and no-CSRF checks |
| [checks.log](./checks.log) | Backend tests, frontend check/build, AI unit check, Helm lint, Compose config; all exit 0 |
| [make-check.log](./make-check.log) | `make check` exit 0; OpenAPI sync and secret scan clean |
| [docker-build.log](./docker-build.log) | Compose images and full production backend image built; migration CLI verified inside image |

Test identities were local `phase4-e2e` (Admin) and `phase4-staff` (Staff) in
the local Keycloak realm. The AI service ran against the local backend and
Keycloak. No production credentials or data are included.

The final Docker image build completed after the local Docker daemon recovered;
the full production backend image contains `/app/inventory-keycloak-migrate`.
