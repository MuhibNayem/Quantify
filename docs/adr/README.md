# Architecture Decision Records

Architecture decisions are frozen here before implementation crosses a phase
boundary. Each record states its status, context, decision, consequences, and
the conditions under which it may change.

| ADR | Title | Status |
| :--- | :--- | :--- |
| [0001](./0001-auth-architecture.md) | Keycloak authentication architecture | Superseded for registration, recovery, and MFA |
| [0002](./0002-feature-flags.md) | Deployment-controlled phase flags | Accepted |
| [0003](./0003-keycloak-role-sync.md) | Keycloak role and permission synchronization | Accepted |
| [0004](./0004-keycloak-native-auth.md) | Keycloak-native registration, recovery, and OTP | Accepted |

Change control: a superseding ADR is required to change an accepted decision.
The review owner records the replacement date and links the old record.
