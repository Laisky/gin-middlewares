package middlewares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// TestW3CPropagation composes the middleware with application-owned propagation.
func TestW3CPropagation(t *testing.T) {
	const upstream = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	propagator := propagation.TraceContext{}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		req := c.Request
		ctx := propagator.Extract(req.Context(), propagation.HeaderCarrier(req.Header))
		c.Request = req.WithContext(ctx)
		c.Next()
	})
	router.Use(NewLoggerMiddleware())
	router.GET("/", FromStd(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "4bf92f3577b34da6a3ce929d0e0e4736", TraceID(r.Context()))
		span := trace.SpanContextFromContext(r.Context())
		require.True(t, span.IsRemote())
		require.NotEqual(t, TraceID(r.Context()), RequestID(r.Context()))
		out, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://fixture.example", nil)
		require.NoError(t, err)
		propagator.Inject(out.Context(), propagation.HeaderCarrier(out.Header))
		require.Equal(t, upstream, out.Header.Get("traceparent"))
		require.Empty(t, out.Header.Get("baggage"))
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	req.Header.Set("traceparent", upstream)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNoContent, w.Code)
	require.NotEmpty(t, w.Header().Get(RequestIDHeader))
}
