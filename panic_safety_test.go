package middlewares

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestMissingRequestState ensures API helpers reject or skip absent state.
func TestMissingRequestState(t *testing.T) {
	require.Empty(t, TraceID(nil))
	require.Empty(t, RequestID(&gin.Context{}))
	require.NotNil(t, GetLogger((*gin.Context)(nil)))
	require.NotNil(t, Ctx(nil))
	require.NotNil(t, BackgroundCtx(nil))
	require.Error(t, SetCookie(nil, "k", "v"))
	require.Error(t, SetCookie(&gin.Context{}, "k", "v"))
	require.NotPanics(t, func() { NewLoggerMiddleware()(&gin.Context{}) })
	require.Error(t, EnableMetric(nil))
	require.NotPanics(t, func() { BindPrometheus(nil) })
	_, err := NewHTTPMetricSrv(nil)
	require.Error(t, err)
	g, _ := gin.CreateTestContext(httptest.NewRecorder())
	g.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	require.NoError(t, SetCookie(g, "k", "v"))
}
