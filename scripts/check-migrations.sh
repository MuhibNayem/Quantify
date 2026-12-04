#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DSN="${1:-${DATABASE_URL:-}}"

if [ -z "$DSN" ]; then
  echo "Usage: $0 <postgres-dsn>" >&2
  exit 1
fi

cd "$ROOT_DIR/backend"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
BIN="$TMP_DIR/migrator"

go build -o "$BIN" ./cmd/migrator

version() {
  "$BIN" -cmd version -dsn "$DSN" | sed -n 's/^version=\([0-9-]*\).*/\1/p'
}

echo "Applying migrations to an empty database..."
"$BIN" -cmd up -dsn "$DSN"

CURRENT="$(version)"
if [ -z "$CURRENT" ] || [ "$CURRENT" -le 0 ]; then
  echo "Migration up did not reach a positive version (got '${CURRENT:-empty}')" >&2
  exit 1
fi
echo "Reached version $CURRENT"

echo "Reverting every migration..."
for _ in $(seq 1 50); do
  CURRENT="$(version)"
  if [ "$CURRENT" -eq 0 ]; then
    break
  fi
  "$BIN" -cmd down -dsn "$DSN"
done

CURRENT="$(version)"
if [ "$CURRENT" -ne 0 ]; then
  echo "Migrations did not revert to version 0 (got $CURRENT)" >&2
  exit 1
fi
echo "Reached version 0"

echo "Re-applying migrations..."
"$BIN" -cmd up -dsn "$DSN"
FINAL="$(version)"
if [ -z "$FINAL" ] || [ "$FINAL" -le 0 ]; then
  echo "Migration re-apply failed (got '${FINAL:-empty}')" >&2
  exit 1
fi
echo "Migration up/down/up passed at version $FINAL"
