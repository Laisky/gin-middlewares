#!/usr/bin/env bash
# Fail on a direct, transitive, or test dependency on any root go-utils major.
set -euo pipefail
export GOWORK=off GOTOOLCHAIN=local
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
tmp="$(mktemp)"
trap 'rm -f -- "$tmp"' EXIT
go list -m all > "$tmp"
go mod graph >> "$tmp"
go list -deps -test ./... >> "$tmp"
if grep -E '(^|[[:space:]])github\.com/Laisky/go-utils([/@[:space:]]|$)' "$tmp"; then
  printf '%s\n' 'The middleware graph must not include the root go-utils module.' >&2
  exit 1
fi
