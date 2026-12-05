#!/usr/bin/env bash
# Validate the selected root go-utils module in a go list -m all graph.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  printf 'Usage: %s {none|v6|v7} modules.txt\n' "$0" >&2
  exit 2
fi

major=$1
modules=$2
case "$major" in
  none|v6|v7) ;;
  *) printf 'Unknown consumer variant: %s\n' "$major" >&2; exit 2 ;;
esac
if [[ ! -f "$modules" || ! -r "$modules" ]]; then
  printf 'Cannot read module list: %s\n' "$modules" >&2
  exit 2
fi

# Inspect exact module paths, not similarly named repositories or submodules.
# Return a nonzero status if the selected major is missing or another is present.
awk -v major="$major" '
  $1 ~ /^github[.]com\/Laisky\/go-utils(\/v[0-9]+)?$/ {
    if (major != "none" && $1 == "github.com/Laisky/go-utils/" major) {
      found = 1
    } else {
      print "Unexpected go-utils module in " major " consumer: " $1
      invalid = 1
    }
  }
  END {
    if (major != "none" && !found) {
      print "Missing expected go-utils module in " major " consumer"
      invalid = 1
    }
    if (invalid) exit 1
  }
' < "$modules" >&2
