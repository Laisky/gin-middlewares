#!/usr/bin/env bash
# Build and exercise the same positive JWT fixture against two independent Go graphs.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo 'usage: jwt-interop.sh <baseline-checkout> <candidate-checkout>' >&2
  exit 2
fi

baseline="$(cd -- "$1" && pwd)"
candidate="$(cd -- "$2" && pwd)"
fixture="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/jwt-interop.go.txt"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

export GOWORK=off GOTOOLCHAIN=local
test "$(git -C "$baseline" rev-parse HEAD)" = 114404b102a588c29827f1a889be744a1272a120

build_peer() {
  local checkout="$1" middleware_major="$2" utils_major="$3"
  sed -e "s/MIDDLEWARE_MAJOR/$middleware_major/g" -e "s/UTILS_MAJOR/$utils_major/g" \
    "$fixture" > "$work/$middleware_major.go"
  (
    cd -- "$checkout"
    test "$(go list -mod=readonly -m)" = "github.com/Laisky/gin-middlewares/$middleware_major"
    go build -mod=readonly -o "$work/$middleware_major" "$work/$middleware_major.go"
  )
}

build_peer "$baseline" v7 v6
build_peer "$candidate" v8 v7
for algorithm in HS256 ES256; do
  for direction in 'v7 v8' 'v8 v7'; do
    read -r signer verifier <<< "$direction"
    issued_at=$(( $(date +%s) - 60 ))
    "$work/$signer" sign "$algorithm" "$work/token" "$issued_at"
    "$work/$verifier" verify "$algorithm" "$work/token" "$issued_at"
    printf '%s %s -> %s passed (raw and Bearer)\n' "$algorithm" "$signer" "$verifier"
  done
done
