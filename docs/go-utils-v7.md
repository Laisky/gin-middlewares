# Upgrade to gin-middlewares v8 and go-utils v7

gin-middlewares v8 uses `github.com/Laisky/gin-middlewares/v8` and
`github.com/Laisky/go-utils/v7`. It requires **Go 1.27.0 or newer**. If you
need Go 1.26, keep gin-middlewares v7 with go-utils v6 at the interacting
boundary.

## Compile-time changes

Go treats types from different import paths as distinct, even when their names
and definitions look the same.

| gin-middlewares API | Required type in v8 |
| --- | --- |
| `Logger`, `SetLogger`, `GetLogger`, `WithLogger` | `go-utils/v7/log.Logger`. Update logger implementations and mocks, including methods returning `*log.LoggerT` or using `log.Level`. |
| `WithAuthJWT` | `go-utils/v7/jwt.JWT`. Update both `Sign` and `ParseClaims` on injected implementations and mocks to use the v7 `...jwt.DivideOption`, not the v6 type. |
| `TraceID(*gin.Context)` | Returns `go-utils/v7.JaegerTracingID` and `error`. Update typed assignments, wrappers, and function signatures, or use the string representation at a text boundary. |

## Context values and silent misses

- **Logger:** `SetLogger` stores under a `go-utils/v7.CtxKey("gmw-logger")`.
  A v6 key cannot read that entry from Gin or standard contexts. Use the
  matching `GetLogger` helper; a mismatched helper can silently return a
  fallback logger.
- **Trace:** `TraceID` reads/writes a string in Gin under
  `go-utils/v7.TracingKey`. `Ctx` and `BackgroundCtx` expose the trace under
  the same typed key in an ordinary context, with value type
  `go-utils/v7.JaegerTracingID`. A lookup with the v6 key misses even though
  the HTTP trace-header name and value format remain unchanged.
- **Gin bridge:** `Ctx`, `BackgroundCtx`, and `FromStd` embed Gin under the
  gin-middlewares version's own typed `CtxKeyGin`. Recover it with
  `GetGinCtxFromStdCtx` from the same middleware major that embedded it.
  Passing a non-nil `*gin.Context` directly does not require a bridge lookup.
- **Lock:** `LockableMw` uses `string(CtxKeyLock)` in Gin. The string key is
  unchanged, so the lock can be found when given a direct `*gin.Context`.
  `GetLockFromCtx`, `CtxLock`, `CtxUnlock`, `CtxRLock`, and `CtxRUnlock`
  still need the matching Gin bridge when passed a standard context.

## Upgrade the boundary together

1. Update gin-middlewares imports from `/v7` to `/v8` and go-utils imports
   from `/v6` to `/v7` in the same change for code that exchanges loggers,
   JWT implementations, typed trace values, or contexts.
2. Update custom implementations, mocks, and transitive packages that provide
   or consume those values. Prefer the matching middleware accessors to manual
   key lookups.
3. Rebuild and run consumer tests. Both majors may coexist in one module
   graph if they are used independently. Do not mix them across a typed
   boundary. There is no dual-key fallback or compatibility adapter.

The [external consumer tests](../tests/consumercompat) check matching and
mixed-major behavior with the published middleware at the prior v7 baseline
and the local v8 candidate in one consumer graph. They do not bring v7 into
the production module's graph:

```sh
cd tests/consumercompat
go test -mod=readonly ./...
```

## JWT behavior and diagnostics

The token wire format and default HS256 signer are unchanged. HS256 does not
emit public-key migration warnings. The built-in go-utils JWT generic methods
`Sign` and `ParseClaims` support HS256 and ES256. Successful ES256 operations
can emit advisory WARN logs on go-utils' `log.Shared`, bounded to once per
process per algorithm and operation, without reporting token or key material.

Go-utils also exposes an explicit RS256 verification method, but gin-middlewares
calls the generic methods. Configuring the built-in JWT as RS256 does not
enable RS256 in middleware: those generic methods return an unsupported
sign-method error. A custom `go-utils/v7/jwt.JWT` implementation passed through
`WithAuthJWT` can define its own algorithms and diagnostics. This migration
adds neither a built-in RS256 path nor any post-quantum JWT algorithm.

The [cross-version JWT harness](../.github/scripts/jwt-interop.sh) separately
builds peers against their own dependency graphs and verifies HS256 and ES256
tokens in both directions, including Authorization header and claims parity.
Broader type decoupling is tracked in
[go-utils issue #162](https://github.com/Laisky/go-utils/issues/162).
