# v9 boundary, migration and verification

This addresses [go-utils #162](https://github.com/Laisky/go-utils/issues/162).
The baseline is released v8.0.0 (`c94605dec2ab8f3d2e847ca96f4a0a38f968ea9b`).
v9 is a new module path because the public types and context ownership change.
Publishing or merging this PR is separate from deploying or migrating any app.

## Problem and behavior inventory

v8 exposes go-utils' logger and JWT signatures, provider-specific trace IDs, and
keys shared across gin and standard contexts. Go treats named types in separate
major paths as distinct. The v8 [consumer check](go-utils-v7.md) reproduces
incompatible logger/JWT signatures and mixed-major request keys; changing a
crypto helper in go-utils should not require a middleware release. The new
dependency gate also rejects the real v8 graph before evaluating the candidate.

| Capability | v9 change |
| --- | --- |
| Request logger, contextual fields, configurable level and optional status colors | Inject `*slog.Logger` via `WithLogger`; use `WithLevel(slog.LevelInfo)` (default Debug); use `GetLogger(ctx)`, `LoggerFromContext(ctx)` or `SetLogger(ctx, logger)`. The logger/handler and filtering policy remain app-owned. The app default is used when no request or configured logger exists. The package no longer maintains a mutable global. |
| Log metadata | `method`, `route`, `request_id`, optional `trace_id`, `remote` and `host` are structured attributes. Access records include integer `status`, duration (native slog duration), and byte counts. The duration is measured **after** the handler, not during entry decoration. Route templates replace raw URLs; raw query/body/header contents are not logged. Adjust any dashboards that depended on the old formatted `cost`, sizes, or raw URL text. |
| JWT validation, identity and issuance | Inject a typed `VerifyTokenFunc[P]` with `NewAuth`, then use `auth.Middleware()` and `auth.Principal(ctx)`. For caller-managed errors use `auth.Authenticate(request)`. Default input is an explicit Bearer header; apps that intentionally use another source can supply `WithTokenSource`. Missing/invalid credentials result in 401 and verifier outages in 503. Continue to issue/sign in application code and use `SetBearerToken` to write a preissued credential; cookie helpers remain available. No token format, algorithm, key, or security policy is implicitly selected by middleware. |
| Trace propagation and request correlation | Wrap the app router with OpenTelemetry instrumentation when needed (e.g. `otelgin` with `propagation.TraceContext{}` and an app-owned tracer provider; use outbound instrumentation too). `TraceID` reads the valid standard span context. It is empty without a span. The logger middleware assigns a separate `X-Request-ID` for correlation, not from untrusted incoming headers. Deliberately migrate Jaeger-only clients to W3C propagation; no custom dual parser or auto-propagated baggage in core. |
| Standard HTTP handlers, locks and detached work | `FromStd` just adapts a handler over the original request. Use `Ctx(c)` or `c.Request.Context()`, and obtain the request lock through `GetLockFromCtx` or the existing lock helpers. The same lock is available from both Gin and ordinary Go handlers. Use `BackgroundCtx` only for deliberately detached work: it carries logging/correlation but not cancellation, identity, the lock or a pooled Gin context. Pass concrete writer/request parameters rather than looking up a Gin pointer from another goroutine. |
| Cookies, Prometheus and pprof | Existing cookie options/defaults and metrics registration remain; application logger ownership also applies to diagnostics. A missing metrics lifetime context now returns a configuration error rather than starting an unusable background goroutine. |

## Zap does not need replacing

Retain an existing Zap backend at the application boundary. For the fork used
in go-ramjet, [the tested app-owned handler](../tests/consumers/zap_handler.go.txt)
forwards to the existing Zap core. The consumer tests check the sink, filtering,
hook, caller and structured field/group behavior. Do not add a dependency on
Zap to middleware core to ship this adapter. Other app handlers (JSON, text,
or exporters) can be injected without changing middleware.

A go-ramjet source audit found the substantial migration cost in
`GetLogger`/`SetLogger` calls, most using Zap fields or a Zap-backed logger,
not JWT issuance. Its router also registers the request lock before downstream
handlers. The consumer fixture covers that composition (injected forked Zap,
standard context, the shared stream lock and protected HTTP routes). An isolated port of the actual go-ramjet `library/web` package at
[`81caa44c`](https://github.com/Laisky/go-ramjet/tree/81caa44c032b666788c1c5446c3116b3dd060570/library/web)
preserved its go-utils v6 and Zap backend and passed six selected ordinary
HTTP tests: security headers, path normalization, metadata, and cancellation,
timeout, and error responses. The port changed logger wiring/types and used
the tested Zap example; it did not change route logic or go-ramjet's repository.
Other call sites must be ported when go-ramjet chooses to adopt v9.

## Reproduce

```sh
GOWORK=off go test -race ./...
GOWORK=off go vet ./...
GOWORK=off go build ./...
GOWORK=off go mod verify
bash .github/scripts/no-go-utils.sh
bash .github/scripts/independent-consumers.sh
(cd tests/perf && GOWORK=off GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkRequest$' -benchmem -count=8 -benchtime=120ms)
(cd tests/perf && GOWORK=off RUN_LOOPBACK_PERF=1 GOMAXPROCS=2 go test -run '^TestLoopback$' -count=3 -v)
```

The CI graph guard checks production and test packages, module selection and
edges. The three consumer runs are isolated and exercise real HS256 and ES256 signed credentials
with equivalent policy: no go-utils, v6, and v7. The no-go-utils fixture still
uses the app's Zap handler and standalone JWT implementation. Historical
v7/v8-specific tests live on those branches; v9 replaces them with independent
consumer coverage rather than testing a dependency it no longer owns.

Sources: [Go logging](https://pkg.go.dev/log/slog), [Google Go interface policy](https://google.github.io/styleguide/go/decisions#interfaces),
[Google Cloud Go logging](https://docs.cloud.google.com/go/docs/observability),
[IETF JWT best current practices](https://www.rfc-editor.org/rfc/rfc8725.html),
[OpenTelemetry Go](https://opentelemetry.io/docs/languages/go/instrumentation/),
and [W3C Trace Context](https://www.w3.org/TR/trace-context/).

## Performance method

The recorder fixture uses the same Gin route and request, with JSON produced
into discard sinks and a real HS256 verifier for the protected scenario.
The two libraries are linked into the same benchmark binary to control machine
and toolchain differences; the independent module counts below are measured
separately. The loopback check uses real HTTP connections, 16 clients,
100 warm-up and 8,000 measured requests per row. Results cover the local
request path, not a production service or network, external JWT providers,
tracing exporters, metrics scrape throughput, or a live go-ramjet migration.

### Results

Go 1.27.4 linux/amd64, AMD EPYC 9V74, GOMAXPROCS=2. Recorder rows are the
median of eight short runs per variant. The v8/v9 router-only row does
not exercise changed code and shows the size of small timing variation.

| Recorder scenario | Median ns/op, v8 → v9 | B/op, v8 → v9 | Allocations/op, v8 → v9 |
| --- | ---: | ---: | ---: |
| Router only (control) | 168 → 176 | 208 → 208 | 4 → 4 |
| Filtered access log | 4,709 → 2,547 | 6,099 → 2,689 | 47 → 31 |
| JSON access log | 5,552 → 3,330 | 6,367 → 2,705 | 49 → 33 |
| Cookie and request lock | 2,755 → 1,281 | 2,616 → 1,608 | 36 → 15 |
| Verified HS256, lock, JSON access log | 11,175 → 9,060 | 8,441 → 5,255 | 91 → 74 |

Loopback medians are from three runs per scenario (times in ms).

| Scenario | Requests/s, v8 → v9 | p50 | p95 | p99 |
| --- | ---: | ---: | ---: | ---: |
| JSON log | 47,728 → 57,262 | 0.236 → 0.208 | 1.022 → 0.874 | 1.353 → 1.252 |
| Auth + JSON | 34,218 → 36,342 | 0.338 → 0.328 | 1.255 → 1.253 | 1.700 → 1.760 |

The largest changes are fewer logger/context allocations, no query-string
parsing in the logger, and fewer auxiliary context lookups. These are
candidates for the gains, not isolated causal estimates. Protected-route p95
was essentially flat and median p99 was slightly higher in this short loopback
sample; do not infer a tail-latency improvement from the microbenchmarks.
Keep performance checks opt-in rather than enforcing noisy wall-clock targets
in CI. See [Go diagnostics](https://go.dev/doc/diagnostics) and
[Google Cloud load testing](https://docs.cloud.google.com/load-balancing/docs/backend-service-load-testing).

On separate root graphs, selected modules fell from 192 to 154 and package
nodes returned by `go list -deps -test ./...` from 442 to 409, using the same
toolchain and including tests. The external performance module is intentionally
excluded: it imports both releases for comparison.
