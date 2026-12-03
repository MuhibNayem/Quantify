#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SWAG_BIN="${SWAG_BIN:-swag}"

if ! command -v "$SWAG_BIN" >/dev/null 2>&1; then
  echo "swag is required. Install it with:" >&2
  echo "  go install github.com/swaggo/swag/cmd/swag@v1.16.6" >&2
  exit 1
fi

cd "$ROOT_DIR/backend"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
OUT_DIR="$TMP_DIR/api"
mkdir -p "$OUT_DIR"

"$SWAG_BIN" init -g cmd/server/main.go -o "$OUT_DIR" \
  --parseInternal --parseDependency --parseDepth 3 >/dev/null
gofmt -w "$OUT_DIR/docs.go"

for artifact in docs.go swagger.json swagger.yaml; do
  if ! diff -u "api/$artifact" "$OUT_DIR/$artifact"; then
    echo "OpenAPI drift detected in api/$artifact. Regenerate with:" >&2
    echo "  cd backend && swag init -g cmd/server/main.go -o api --parseInternal --parseDependency --parseDepth 3" >&2
    exit 1
  fi
done

echo "OpenAPI artifacts are in sync"
