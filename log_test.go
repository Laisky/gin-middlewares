package middlewares

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestLoggerMiddleware checks request fields, privacy, correlation and accurate duration.
func TestLoggerMiddleware(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&output, nil))
		r := gin.New()
		r.Use(NewLoggerMiddleware(WithLogger(logger), WithLevel(slog.LevelInfo)))
		r.POST("/account/:name", FromStd(func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()
			require.NotEmpty(t, RequestID(ctx))
			require.Empty(t, TraceID(ctx))
			GetLogger(ctx).InfoContext(ctx, "handler row")
			time.Sleep(12 * time.Millisecond)
			w.WriteHeader(http.StatusCreated)
			_, err := w.Write([]byte("fixture"))
			require.NoError(t, err)
		}))
		req := httptest.NewRequest(http.MethodPost, "/account/private-path?arbitrary=private-query", strings.NewReader("sensitive input"))
		req.Header.Set("Authorization", "Bearer private-credential")
		req.Header.Set(RequestIDHeader, "external-id")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusCreated, w.Code)
		id := w.Header().Get(RequestIDHeader)
		require.NotEmpty(t, id)
		require.NotEqual(t, "external-id", id)
		got := output.String()
		require.Equal(t, 2, strings.Count(got, `"request_id":"`+id+`"`))
		require.Contains(t, got, `"route":"/account/:name"`)
		require.Contains(t, got, `"duration":12000000`)
		require.Contains(t, got, `"response_size":7`)
		require.Contains(t, got, `"request_size":15`)
		for _, private := range []string{"private-path", "private-query", "sensitive input", "private-credential", "external-id"} {
			require.NotContains(t, got, private)
		}
	})
}

// TestBackgroundCtx verifies deliberate detachment without carrying request values.
func TestBackgroundCtx(t *testing.T) {
	type privateKey struct{}
	base, cancel := context.WithCancel(context.WithValue(context.Background(), privateKey{}, "private"))
	defer cancel()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(base, http.MethodGet, "/", nil)
	logger := slog.New(slog.DiscardHandler)
	SetLogger(c, logger)
	rctx := context.WithValue(Ctx(c), requestIDKey{}, "fixture-request-id")
	c.Request = c.Request.WithContext(rctx)
	ctx := BackgroundCtx(c)
	cancel()
	require.ErrorIs(t, Ctx(c).Err(), context.Canceled)
	require.NoError(t, ctx.Err())
	require.Nil(t, ctx.Value(privateKey{}))
	require.Same(t, logger, GetLogger(ctx))
	require.Equal(t, "fixture-request-id", RequestID(ctx))
}
