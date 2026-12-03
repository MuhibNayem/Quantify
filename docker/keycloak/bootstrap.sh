#!/usr/bin/env bash
# Idempotent post-start identity bootstrap.
#
# Realm JSON intentionally contains no client secrets. This script waits for
# Keycloak, sets the confidential client secrets from the environment, and
# grants the provisioner/AI service accounts only the roles they need.
set -euo pipefail

KC_URL="${KC_URL:-http://keycloak:8080}"
KC_REALM="${KEYCLOAK_REALM:-quantify}"
KC_ADMIN="${KEYCLOAK_ADMIN:-admin}"
KC_ADMIN_PASSWORD="${KEYCLOAK_ADMIN_PASSWORD:?KEYCLOAK_ADMIN_PASSWORD is required}"
KCADM="${KCADM:-/opt/keycloak/bin/kcadm.sh}"

log() { printf '[keycloak-bootstrap] %s\n' "$*"; }

log "waiting for ${KC_URL}"
for attempt in $(seq 1 60); do
	if "$KCADM" config credentials \
		--server "$KC_URL" \
		--realm master \
		--user "$KC_ADMIN" \
		--password "$KC_ADMIN_PASSWORD" >/dev/null 2>&1; then
		break
	fi
	if [ "$attempt" -eq 60 ]; then
		log "Keycloak did not become ready"
		exit 1
	fi
	sleep 2
done

for attempt in $(seq 1 60); do
	if "$KCADM" get "realms/${KC_REALM}" >/dev/null 2>&1; then
		break
	fi
	if [ "$attempt" -eq 60 ]; then
		log "realm ${KC_REALM} was not imported"
		exit 1
	fi
	sleep 2
done

client_id() {
	"$KCADM" get clients -r "$KC_REALM" -q "clientId=$1" --fields id --format csv --noquotes |
		tail -n 1 | tr -d '\r'
}

set_secret() {
	local cid="$1" secret="$2"
	if [ -z "$secret" ]; then
		log "no secret supplied for $cid (skipping rotation)"
		return 0
	fi
	local id
	id="$(client_id "$cid")"
	if [ -z "$id" ]; then
		log "client $cid not found"
		return 1
	fi
	"$KCADM" update "clients/${id}" -r "$KC_REALM" \
		-s "secret=${secret}" \
		-s fullScopeAllowed=true >/dev/null
	log "client secret set for $cid"
}

ensure_protocol_mapper() {
	local cid="$1" name="$2" payload="$3" id existing
	id="$(client_id "$cid")"
	if [ -z "$id" ]; then
		log "client $cid not found"
		return 1
	fi
	existing="$("$KCADM" get "clients/${id}/protocol-mappers/models" -r "$KC_REALM" --fields name --format csv --noquotes 2>/dev/null | tr -d '\r' || true)"
	if printf '%s\n' "$existing" | grep -qx "$name"; then
		return 0
	fi
	"$KCADM" create "clients/${id}/protocol-mappers/models" -r "$KC_REALM" -b "$payload" >/dev/null
	log "protocol mapper $name ensured for $cid"
}

ensure_audience_mapper() {
	ensure_protocol_mapper "$1" "quantify-api-audience" '{
		"name": "quantify-api-audience",
		"protocol": "openid-connect",
		"protocolMapper": "oidc-audience-mapper",
		"consentRequired": false,
		"config": {
			"included.client.audience": "quantify-api",
			"access.token.claim": "true",
			"id.token.claim": "false",
			"introspection.token.claim": "true"
		}
	}'
}

ensure_realm_roles_mapper() {
	ensure_protocol_mapper "$1" "realm-roles" '{
		"name": "realm-roles",
		"protocol": "openid-connect",
		"protocolMapper": "oidc-usermodel-realm-role-mapper",
		"consentRequired": false,
		"config": {
			"claim.name": "realm_access.roles",
			"jsonType.label": "String",
			"multivalued": "true",
			"access.token.claim": "true",
			"id.token.claim": "true",
			"userinfo.token.claim": "true"
		}
	}'
}

set_secret "quantify-backend" "${KEYCLOAK_BACKEND_CLIENT_SECRET:-}"
set_secret "quantify-provisioner" "${KEYCLOAK_PROVISIONER_CLIENT_SECRET:-}"
set_secret "quantify-ai-service" "${KEYCLOAK_AI_CLIENT_SECRET:-}"

"$KCADM" update "realms/${KC_REALM}" \
	-s registrationAllowed=false \
	-s resetPasswordAllowed=false \
	-s eventsExpiration=7776000 >/dev/null 2>&1 || true

backend_id="$(client_id "quantify-backend")"
if [ -n "$backend_id" ]; then
	app_public_url="${APP_PUBLIC_URL:-http://localhost:3000}"
	app_public_url="${app_public_url%/}"
	redirect_uris="[\"${app_public_url}/login\",\"${app_public_url}/login?verified=1\",\"${app_public_url}/login?reset=1\",\"http://localhost:3000/login\",\"http://localhost:3000/login?verified=1\",\"http://localhost:3000/login?reset=1\",\"http://localhost:5175/login\",\"http://localhost:5175/login?verified=1\",\"http://localhost:5175/login?reset=1\",\"http://localhost:8080/auth/callback\",\"https://api.quantify.local/auth/callback\""
	if [ -n "${OIDC_REDIRECT_URL:-}" ]; then
		redirect_uris="${redirect_uris},\"${OIDC_REDIRECT_URL}\""
	fi
	redirect_uris="${redirect_uris}]"
	"$KCADM" update "clients/${backend_id}" -r "$KC_REALM" \
		-s directAccessGrantsEnabled=true \
		-s standardFlowEnabled=true \
		-s "redirectUris=${redirect_uris}" >/dev/null
	log "backend action-email redirects ensured"
fi

# Provisioner: manage users/invites/resets and reconcile the app's role and
# permission composites. `manage-realm` is required for role CRUD in Keycloak;
# the app's role sync endpoint is permission-gated and audited.
if [ -n "${KEYCLOAK_PROVISIONER_CLIENT_SECRET:-}" ]; then
	for role in manage-users view-users query-users view-realm manage-realm; do
		"$KCADM" add-roles -r "$KC_REALM" \
			--uusername "service-account-quantify-provisioner" \
			--cclientid realm-management \
			--rolename "$role" >/dev/null 2>&1 || true
	done
	log "provisioner service-account roles ensured"
fi

# AI service: one realm role, mapped to the dedicated local AIService role.
if [ -n "${KEYCLOAK_AI_CLIENT_SECRET:-}" ]; then
	"$KCADM" add-roles -r "$KC_REALM" \
		--uusername "service-account-quantify-ai-service" \
		--rolename AIService >/dev/null 2>&1 || true
	ensure_audience_mapper "quantify-ai-service"
	ensure_realm_roles_mapper "quantify-ai-service"
	log "AI service-account role ensured"
fi

log "bootstrap complete"
