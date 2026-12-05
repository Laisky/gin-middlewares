package middlewares

import (
	"context"
	"crypto/rand"

	"go.opentelemetry.io/otel/trace"
)

type requestIDKey struct{}

// RequestIDHeader reports the server's request correlation ID. It is not a
// distributed trace header or an authentication credential.
const RequestIDHeader = "X-Request-ID"

// TraceID returns the active OpenTelemetry trace ID, or an empty string when
// tracing is absent. Configure propagation at the application boundary.
func TraceID(ctx context.Context) string {
	span := trace.SpanContextFromContext(standardContext(ctx))
	if !span.IsValid() {
		return ""
	}
	return span.TraceID().String()
}

// RequestID returns the locally assigned request ID, or an empty string.
func RequestID(ctx context.Context) string {
	id, _ := standardContext(ctx).Value(requestIDKey{}).(string)
	return id
}

// newRequestID creates a locally trusted correlation identifier.
func newRequestID() string {
	return rand.Text()
}

// copyCorrelation copies observability identifiers to an explicitly detached context.
func copyCorrelation(dst, src context.Context) context.Context {
	if id := RequestID(src); id != "" {
		dst = context.WithValue(dst, requestIDKey{}, id)
	}
	if span := trace.SpanContextFromContext(src); span.IsValid() {
		dst = trace.ContextWithSpanContext(dst, span)
	}
	return dst
}
