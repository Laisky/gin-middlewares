# gin-middlewares v8: go-utils v7

v8 is the go-utils v7 line of this module. The only source change from v7 is
the dependency major: every go-utils import moves from `go-utils/v6` to
`go-utils/v7`, and the module path becomes `github.com/Laisky/gin-middlewares/v8`.
go-utils v7 requires Go 1.27, so v8 does too; consumers on Go 1.26 stay on v7.

## Why this is a new major

The exported API carries go-utils types: `Logger` and the `SetLogger` /
`GetLogger` / `WithLogger` helpers use `go-utils/v7/log.Logger`, and the
request logger is stored under a typed `go-utils/v7.CtxKey("gmw-logger")`.
Go context and gin keys compare by type and value, so a consumer that probes
the key or asserts the logger type with go-utils v6 would silently miss a
logger set by v8 (and v7 would miss one set by a go-utils v7 consumer).

Upgrade go-utils and this module in the same change. Do not mix
`gin-middlewares/v7` with `go-utils/v7` in one consumer.

## Behavior

Middleware behavior, defaults and wire output are unchanged. go-utils v7 adds
bounded, advisory WARN logs (at most once per process per algorithm and
operation) when a classical public-key operation succeeds. The default
`NewAuth` signer is HS256 and stays quiet; a caller that passes an ES256 or
RS256 signer through `WithAuthJWT` sees one such WARN per operation. They are
emitted on go-utils' `log.Shared`, carry no token or key material, and do not
change which tokens are accepted.

The consumer workflow now runs the v7 graph (`114404b`) as the baseline and
the v8 candidate on Go 1.27.4.
