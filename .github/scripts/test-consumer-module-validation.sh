#!/usr/bin/env bash
# Check the exact graph assertion used by the standalone consumer fixtures.
set -euo pipefail
scripts="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
modules="$tmp/modules.txt"

assert_status() {
  local expected=$1 major=$2 input=$3 actual
  if bash "$scripts/validate-consumer-modules.sh" "$major" "$input" > "$tmp/output" 2>&1; then
    actual=0
  else
    actual=$?
  fi
  if [[ "$actual" != "$expected" ]]; then
    printf 'Expected status %s for %s, got %s\n' "$expected" "$major" "$actual" >&2
    cat "$tmp/output" >&2
    exit 1
  fi
}

printf '%s\n' 'example.com/consumer' 'github.com/Laisky/go-utils-ext/v7 v7.0.0' 'github.com/Laisky/go-utils/extra v1.0.0' > "$modules"
assert_status 0 none "$modules"
assert_status 1 v6 "$modules"
assert_status 1 v7 "$modules"

for major in v6 v7; do
  printf 'github.com/Laisky/go-utils/%s %s.0.0\n' "$major" "$major" > "$modules"
  assert_status 0 "$major" "$modules"
  assert_status 1 none "$modules"
done

printf '%s\n' 'github.com/Laisky/go-utils v1.0.0' > "$modules"
assert_status 1 none "$modules"
printf '%s\n' 'github.com/Laisky/go-utils/v7 v7.0.0' >> "$modules"
assert_status 1 v7 "$modules"

printf '%s\n' 'github.com/Laisky/go-utils/v6 v6.4.0' 'github.com/Laisky/go-utils/v7 v7.0.0' > "$modules"
assert_status 1 v6 "$modules"
assert_status 1 v7 "$modules"

printf '%s\n' 'github.com/Laisky/go-utils/v23 v23.0.0' > "$modules"
assert_status 1 none "$modules"
assert_status 2 none "$tmp/missing.txt"
assert_status 2 none "$tmp"
chmod 000 "$modules"
# Superusers can still read mode-000 files; missing/non-file input above
# exercises the same failure path when the permission check cannot.
if [[ ! -r "$modules" ]]; then
  assert_status 2 none "$modules"
fi

printf '%s\n' 'Consumer dependency validator regressions passed.'
