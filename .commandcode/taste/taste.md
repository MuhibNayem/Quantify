# Workflow & Collaboration

- Likes work organized as an explicit multi-phase roadmap: asks for each new requirement to be folded into the phased enterprise plan ("add it into the phases… deeply and in details") rather than delivered as an isolated change. Confidence: 0.55
- Prefers a single-branch workflow: wants feature/version branches deleted from both local and remote so only `main` remains, rather than long-lived per-feature branches. Confidence: 0.6
- Wants design/architecture decisions benchmarked against how established enterprise products actually do it — expects online research into industry leaders' mechanisms (with sources), not just a local opinion, before accepting a recommendation. Confidence: 0.55
- Sets the acceptance boundary himself: verify through local Docker Compose plus repository checks/gates, and do NOT treat missing CI, staging, or production deployment as an unfinished item — infrastructure and production cutover are his to do after all phases are complete. Confidence: 0.8

# Deployment & Architecture

- Insists the product is NOT SaaS: each customer runs their own installation with a separate database and never shares data in a combined multi-tenant store — evaluate architecture, security, and scaling decisions against a single-tenant/on-prem model. Confidence: 0.75

# Tooling & Stack

- Wants standard, off-the-shelf identity infrastructure (Keycloak/OIDC) instead of hand-written auth code; expects custom-built JWT/password/session implementations to be replaced by it rather than extended. Confidence: 0.65

# Domain Modeling

- Operates in a business with "no fixed rules" (arbitrary units, any fractional quantity, per-customer and per-transaction negotiated prices), so expects the system to model that flexibility natively via overrides/configurable pricing and unit conversion instead of hard-coded fixed units, fixed caps, or rigid tier rules. Confidence: 0.55
