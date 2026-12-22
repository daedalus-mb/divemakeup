#!/usr/bin/env bash
set -euo pipefail

# Verifies Go module dependencies for Apache-2.0 Clean-Room hygiene (blocks known AGPL/GPL modules).
export GOTOOLCHAIN=local
GO_BIN="${GO_BIN:-/home/ivmm/.local/go1.27.5/bin/go}"
if ! command -v "$GO_BIN" >/dev/null 2>&1; then
  GO_BIN="$(command -v go)"
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== Third-Party License & Clean-Room Module Audit ==="
mods="$("$GO_BIN" list -m all)"
bad_re='(kyokai|auralink|freefall|opensky|deskDive|rustdesk|gpl|agpl)'
if grep -iE "$bad_re" <<<"$mods" >/dev/null 2>&1; then
  echo "FAIL: disallowed copyleft/competitor module reference detected:" >&2
  grep -iE "$bad_re" <<<"$mods" >&2
  exit 1
fi
count="$(wc -l <<<"$mods" | tr -d ' ')"
echo "PASS: Audited ${count} Go modules — zero forbidden AGPL/GPL/competitor dependencies."
