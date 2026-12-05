package middlewares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestFromStd preserves the canonical context, deadline and cancellation.
func TestFromStd(t *testing.T) {
	type key struct{}
	base := context.WithValue(context.Background(), key{}, "value")
	ctx, cancel := context.WithTimeout(base, time.Hour)
	defer cancel()
	g, _ := gin.CreateTestContext(httptest.NewRecorder())
	g.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	called := false
	FromStd(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		require.Same(t, ctx, r.Context())
		require.Equal(t, "value", r.Context().Value(key{}))
		deadline, ok := r.Context().Deadline()
		require.True(t, ok)
		want, _ := ctx.Deadline()
		require.Equal(t, want, deadline)
		cancel()
		require.ErrorIs(t, r.Context().Err(), context.Canceled)
	})(g)
	require.True(t, called)
}
