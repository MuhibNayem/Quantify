#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if command -v gitleaks >/dev/null 2>&1; then
  gitleaks detect --source "$ROOT_DIR" --config "$ROOT_DIR/.gitleaks.toml" --redact --verbose
  exit 0
fi

if command -v docker >/dev/null 2>&1; then
  docker run --rm -v "$ROOT_DIR:/repo" -w /repo \
    zricethezav/gitleaks:latest detect --source /repo --config /repo/.gitleaks.toml --redact --verbose
  exit 0
fi

echo "gitleaks or Docker is required for the secret scan" >&2
exit 1
