#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

docker compose up -d keycloak-db >/dev/null 2>&1 || true
for _ in $(seq 1 60); do
	curl -fsS http://localhost:8080/ready >/dev/null 2>&1 &&
		curl -fsS "${KEYCLOAK_HEALTH_URL:-http://localhost:9005/health/ready}" >/dev/null 2>&1 && break
	sleep 2
done
curl -fsS http://localhost:8080/ready >/dev/null
curl -fsS "${KEYCLOAK_HEALTH_URL:-http://localhost:9005/health/ready}" >/dev/null

bash scripts/phase5-mfa-acceptance.sh
bash scripts/phase5-keycloak-restore.sh

echo "PHASE5_ACCEPTANCE=PASS"
