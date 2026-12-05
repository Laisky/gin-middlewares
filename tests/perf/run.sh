#!/usr/bin/env bash
# Compile each v8 implementation in isolation, then alternate measurement order.
set -euo pipefail
if [[ $# -ne 1 ]]; then printf 'Usage: %s OUTPUT_DIRECTORY\n' "$0" >&2; exit 2; fi
mkdir -p "$1"
output="$(cd "$1" && pwd)"
fixtures="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$fixtures/../.." && pwd)"
temp="$(mktemp -d)"
trap 'rm -rf -- "$temp"' EXIT
export GOWORK=off GOTOOLCHAIN=local GOMAXPROCS="${GOMAXPROCS:-2}"
for variant in baseline candidate; do
  dir="$temp/$variant"
  mkdir "$dir"
  cp "$fixtures/middleware_test.go.txt" "$dir/middleware_test.go"
  cp "$fixtures/$variant.go.txt" "$dir/provider.go"
  (
    cd "$dir"
    go mod init "example.com/gin-middleware-performance/$variant"
    go mod edit -go=1.27.0 -require=github.com/Laisky/gin-middlewares/v8@v8.0.0
    if [[ "$variant" == candidate ]]; then
      go mod edit "-replace=github.com/Laisky/gin-middlewares/v8=$root"
    fi
    go mod tidy
    go test -mod=readonly -c -o perf.test
  )
  : > "$output/$variant.bench.txt"
  : > "$output/$variant.loopback.txt"
done
for round in 1 2 3 4; do
  order=(baseline candidate)
  if (( round % 2 == 0 )); then order=(candidate baseline); fi
  for variant in "${order[@]}"; do
    "$temp/$variant/perf.test" -test.run='^$' -test.bench='^BenchmarkRequest$' \
      -test.benchmem -test.count=2 -test.benchtime=120ms >> "$output/$variant.bench.txt"
    RUN_LOOPBACK_PERF=1 "$temp/$variant/perf.test" -test.run='^TestLoopback$' -test.v \
      >> "$output/$variant.loopback.txt"
  done
done
printf 'Results: %s\n' "$output"
