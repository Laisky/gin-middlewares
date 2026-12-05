package tracing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	middlewares "github.com/Laisky/gin-middlewares/v8"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type observation struct {
	span                                               trace.SpanContext
	traceID, requestID, requestIDHeader, baggageHeader string
	baggageItems                                       int
}

type serverResult struct {
	observation observation
	log         []byte
}

// Start a server and signal only after Gin's outer instrumentation and the
// access logger have returned, not merely when the response reaches the client.
func serve(t *testing.T, name string, provider *sdktrace.TracerProvider, handler http.HandlerFunc) (string, <-chan serverResult) {
	t.Helper()
	router := gin.New()
	if provider != nil {
		router.Use(otelgin.Middleware(name,
			otelgin.WithTracerProvider(provider),
			otelgin.WithPropagators(propagation.TraceContext{})))
	}

	var log bytes.Buffer
	result := make(chan serverResult, 1)
	seen := make(chan observation, 1)
	router.Use(middlewares.NewLoggerMiddleware(middlewares.WithLogger(slog.New(slog.NewJSONHandler(&log, nil))), middlewares.WithLevel(slog.LevelInfo)))
	router.GET("/", middlewares.FromStd(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		seen <- observation{
			span:            trace.SpanContextFromContext(ctx),
			traceID:         middlewares.TraceID(ctx),
			requestID:       middlewares.RequestID(ctx),
			requestIDHeader: r.Header.Get(middlewares.RequestIDHeader),
			baggageHeader:   r.Header.Get("baggage"),
			baggageItems:    baggage.FromContext(ctx).Len(),
		}
		handler.ServeHTTP(w, r)
	}))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r)
		result <- serverResult{observation: <-seen, log: bytes.Clone(log.Bytes())}
	}))
	t.Cleanup(server.Close)
	return server.URL, result
}

func await(t *testing.T, results <-chan serverResult) serverResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-t.Context().Done():
		t.Fatal("HTTP handler did not complete")
		return serverResult{}
	}
}

func verifyLog(t *testing.T, result serverResult) {
	t.Helper()
	var fields map[string]any
	require.NoError(t, json.Unmarshal(result.log, &fields))
	require.Equal(t, float64(http.StatusNoContent), fields["status"])
	require.Equal(t, result.observation.requestID, fields["request_id"])
	if result.observation.traceID != "" {
		require.Equal(t, result.observation.traceID, fields["trace_id"])
	} else {
		require.NotContains(t, fields, "trace_id")
	}
}

func TestInstrumentedHTTPPropagation(t *testing.T) {
	const (
		remoteHeader  = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
		remoteTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
		remoteSpanID  = "00f067aa0ba902b7"
	)
	for _, tc := range []struct{ name, header string }{
		{"remote parent", remoteHeader},
		{"missing parent", ""},
		{"malformed parent", "00-00000000000000000000000000000000-00f067aa0ba902b7-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := tracetest.NewSpanRecorder()
			provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()), sdktrace.WithSpanProcessor(recorder))
			t.Cleanup(func() { require.NoError(t, provider.Shutdown(context.Background())) })
			downstreamURL, downstreamResults := serve(t, "downstream", provider, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			transport := http.DefaultTransport.(*http.Transport).Clone()
			t.Cleanup(transport.CloseIdleConnections)
			outbound := &http.Client{Transport: otelhttp.NewTransport(transport, otelhttp.WithTracerProvider(provider), otelhttp.WithPropagators(propagation.TraceContext{}))}

			upstreamURL, upstreamResults := serve(t, "upstream", provider, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, downstreamURL, nil)
				if err != nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				res, err := outbound.Do(req)
				if err != nil {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				if err := res.Body.Close(); err != nil {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.WriteHeader(res.StatusCode)
			}))
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, upstreamURL, nil)
			require.NoError(t, err)
			if tc.header != "" {
				req.Header.Set("traceparent", tc.header)
			}
			req.Header.Set("baggage", "fixture=not-propagated")
			req.Header.Set(middlewares.RequestIDHeader, "external-id")
			res, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			require.NoError(t, res.Body.Close())
			require.Equal(t, http.StatusNoContent, res.StatusCode)

			up := await(t, upstreamResults)
			down := await(t, downstreamResults)
			for _, result := range []serverResult{up, down} {
				require.True(t, result.observation.span.IsValid())
				require.False(t, result.observation.span.IsRemote())
				require.Equal(t, result.observation.span.TraceID().String(), result.observation.traceID)
				require.NotEmpty(t, result.observation.requestID)
				require.NotEqual(t, result.observation.traceID, result.observation.requestID)
				require.Zero(t, result.observation.baggageItems)
				verifyLog(t, result)
			}
			require.Equal(t, "fixture=not-propagated", up.observation.baggageHeader)
			require.Empty(t, down.observation.baggageHeader)
			require.Equal(t, "external-id", up.observation.requestIDHeader)
			require.Empty(t, down.observation.requestIDHeader)
			require.Equal(t, up.observation.requestID, res.Header.Get(middlewares.RequestIDHeader))
			require.NotEqual(t, "external-id", up.observation.requestID)
			require.NotEqual(t, up.observation.requestID, down.observation.requestID)
			require.Equal(t, up.observation.traceID, down.observation.traceID)

			spans := recorder.Ended()
			require.Len(t, spans, 3)
			var first, client, second sdktrace.ReadOnlySpan
			for _, span := range spans {
				switch span.SpanKind() {
				case trace.SpanKindClient:
					client = span
				case trace.SpanKindServer:
					switch span.SpanContext().SpanID() {
					case up.observation.span.SpanID():
						first = span
					case down.observation.span.SpanID():
						second = span
					}
				}
			}
			require.NotNil(t, first)
			require.NotNil(t, client)
			require.NotNil(t, second)
			require.Equal(t, first.SpanContext().TraceID(), client.SpanContext().TraceID())
			require.Equal(t, first.SpanContext().TraceID(), second.SpanContext().TraceID())
			require.NotEqual(t, first.SpanContext().SpanID(), client.SpanContext().SpanID())
			require.NotEqual(t, first.SpanContext().SpanID(), second.SpanContext().SpanID())
			require.NotEqual(t, client.SpanContext().SpanID(), second.SpanContext().SpanID())
			require.Equal(t, first.SpanContext().SpanID(), client.Parent().SpanID())
			require.False(t, client.Parent().IsRemote())
			require.Equal(t, client.SpanContext().SpanID(), second.Parent().SpanID())
			require.True(t, second.Parent().IsRemote())
			if tc.header == remoteHeader {
				require.True(t, first.Parent().IsRemote())
				require.Equal(t, remoteSpanID, first.Parent().SpanID().String())
				require.Equal(t, remoteTraceID, first.SpanContext().TraceID().String())
				require.NotEqual(t, remoteSpanID, first.SpanContext().SpanID().String())
			} else {
				require.False(t, first.Parent().IsValid())
				require.NotEqual(t, remoteTraceID, first.SpanContext().TraceID().String())
			}
		})
	}
}

func TestUninstrumentedHTTP(t *testing.T) {
	url, results := serve(t, "untraced", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	result := await(t, results)
	require.False(t, result.observation.span.IsValid())
	require.Empty(t, result.observation.traceID)
	require.NotEmpty(t, result.observation.requestID)
	require.Equal(t, result.observation.requestID, res.Header.Get(middlewares.RequestIDHeader))
	verifyLog(t, result)
}
