#!/usr/bin/env bash
# Compile and run identical acceptance routes in isolated consumer module graphs.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
temp="$(mktemp -d)"
trap 'rm -rf -- "$temp"' EXIT
export GOWORK=off GOTOOLCHAIN=local
for major in none v6 v7; do
  dir="$temp/$major"
  mkdir "$dir"
  cp "$root/tests/consumers/consumer_test.go.txt" "$dir/consumer_test.go"
  cp "$root/tests/consumers/zap_handler.go.txt" "$dir/zap_handler.go"
  (
    cd "$dir"
    go mod init "example.com/middleware-consumer/$major"
    go mod edit -go=1.27.0 "-replace=github.com/Laisky/gin-middlewares/v8=$root" \
      -require=github.com/Laisky/gin-middlewares/v8@v8.0.0 \
      -require=github.com/Laisky/zap@v1.27.1-0.20261006114731-55f41c2b5061 \
      -require=github.com/golang-jwt/jwt/v5@v5.4.0
    case "$major" in
      none) cp "$root/tests/consumers/verifier.go.txt" verifier.go ;;
      v6)
        sed "s/@MAJOR@/$major/g" "$root/tests/consumers/verifier-utils.go.txt" > verifier.go
        go mod edit -require=github.com/Laisky/go-utils/v6@v6.4.1-0.20261028151721-188dec4c3b75 ;;
      v7)
        sed "s/@MAJOR@/$major/g" "$root/tests/consumers/verifier-utils.go.txt" > verifier.go
        go mod edit -require=github.com/Laisky/go-utils/v7@v7.0.0 ;;
    esac
    go mod tidy
    go list -m all > modules.txt
    case "$major" in
      none) ! grep -Eq '^github\.com/Laisky/go-utils(/v[0-9]+)?[[:space:]]' modules.txt ;;
      *) grep -q "^github.com/Laisky/go-utils/$major " modules.txt ;;
    esac
    printf 'Testing consumer with %s\n' "$major"
    go test -race -mod=readonly -count=1 -timeout=3m ./...
  )
done
