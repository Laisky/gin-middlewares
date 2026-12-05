// Package consumercompat is an external consumer of the real v7 and v8 modules.
package consumercompat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	gmw7 "github.com/Laisky/gin-middlewares/v7"
	gmw8 "github.com/Laisky/gin-middlewares/v8"
	utils6 "github.com/Laisky/go-utils/v6"
	log6 "github.com/Laisky/go-utils/v6/log"
	utils7 "github.com/Laisky/go-utils/v7"
	jwt7 "github.com/Laisky/go-utils/v7/jwt"
	log7 "github.com/Laisky/go-utils/v7/log"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

var (
	_ log7.Logger                                        = gmw8.Logger
	_ func(*gin.Context) (utils7.JaegerTracingID, error) = gmw8.TraceID
	_ func(jwt7.JWT) gmw8.AuthOptFunc                    = gmw8.WithAuthJWT
)

// TestMatchingV8Consumer exercises logger injection, trace propagation, and Gin recovery.
func TestMatchingV8Consumer(t *testing.T) {
	const trace = "1234567890:1234567890:1234:1"
	logger, err := log7.NewConsoleWithName("v8-consumer", log7.LevelWarn)
	require.NoError(t, err)
	router := gin.New()
	router.Use(gmw8.NewLoggerMiddleware(gmw8.WithLogger(logger)))
	router.GET("/",
		func(c *gin.Context) {
			require.Equal(t, log7.LevelWarn, gmw8.GetLogger(c).Level())
			gmw8.SetLogger(c, logger)
			for _, ctx := range []context.Context{gmw8.Ctx(c), gmw8.BackgroundCtx(c)} {
				require.Same(t, logger, gmw8.GetLogger(ctx))
				require.Equal(t, utils7.JaegerTracingID(trace), ctx.Value(utils7.TracingKey))
				found, ok := gmw8.GetGinCtxFromStdCtx(ctx)
				require.True(t, ok)
				require.Same(t, c, found)
			}
			c.Status(http.StatusNoContent)
		},
	)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	require.Equal(t, utils6.TracingKey.String(), utils7.TracingKey.String())
	req.Header.Set(utils6.TracingKey.String(), trace)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, trace, rec.Header().Get(utils6.TracingKey.String()))
}

// TestMixedMajors documents where identical-looking names do and do not interoperate.
func TestMixedMajors(t *testing.T) {
	c := &gin.Context{Request: httptest.NewRequest(http.MethodGet, "/", nil)}
	const trace6, trace7 = "1234567890:1234567890:1234:1", "1234567890:1234567890:1234:2"
	logger6, logger7 := log6.Shared.Named("legacy"), log7.Shared.Named("current")
	c.Set(utils6.TracingKey, trace6)
	c.Set(utils7.TracingKey, trace7)
	gmw7.SetLogger(c, logger6)
	gmw8.SetLogger(c, logger7)
	require.Equal(t, logger6, gmw7.GetLogger(c))
	require.Equal(t, logger7, gmw8.GetLogger(c))
	require.Equal(t, trace6, c.GetString(utils6.TracingKey))
	require.Equal(t, trace7, c.GetString(utils7.TracingKey))

	ctx7, ctx8 := gmw7.Ctx(c), gmw8.Ctx(c)
	require.Equal(t, utils6.JaegerTracingID(trace6), ctx7.Value(utils6.TracingKey))
	require.Equal(t, utils7.JaegerTracingID(trace7), ctx8.Value(utils7.TracingKey))
	require.Nil(t, ctx8.Value(utils6.TracingKey))
	require.Nil(t, ctx7.Value(utils7.TracingKey))
	require.Nil(t, ctx8.Value(utils6.CtxKey("gmw-logger")))
	require.Nil(t, ctx7.Value(utils7.CtxKey("gmw-logger")))

	found8, ok := gmw8.GetGinCtxFromStdCtx(ctx8)
	require.True(t, ok)
	require.Same(t, c, found8)
	found7, ok := gmw7.GetGinCtxFromStdCtx(ctx7)
	require.True(t, ok)
	require.Same(t, c, found7)
	require.False(t, ginContextFound(gmw7.GetGinCtxFromStdCtx(ctx8)))
	require.False(t, ginContextFound(gmw8.GetGinCtxFromStdCtx(ctx7)))
	require.True(t, ginContextFound(gmw7.GetGinCtxFromStdCtx(c)))
	require.True(t, ginContextFound(gmw8.GetGinCtxFromStdCtx(c)))

	require.Equal(t, string(gmw7.CtxKeyLock), string(gmw8.CtxKeyLock))
	lock := new(sync.RWMutex)
	c.Set(string(gmw7.CtxKeyLock), lock)
	foundLock, err := gmw8.GetLockFromCtx(c)
	require.NoError(t, err)
	require.Same(t, lock, foundLock)
	_, err = gmw8.GetLockFromCtx(ctx7)
	require.ErrorContains(t, err, "gin context not found")
}

func ginContextFound(_ *gin.Context, ok bool) bool { return ok }

// TestLegacyInjectionDoesNotCompile tests intentional API type errors independently.
func TestLegacyInjectionDoesNotCompile(t *testing.T) {
	for _, tc := range []struct{ fixture, api string }{
		{"legacyjwt", "gmw8.WithAuthJWT"},
		{"legacylogger", "gmw8.WithLogger"},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			out, err := exec.CommandContext(t.Context(), filepath.Join(runtime.GOROOT(), "bin", "go"),
				"test", "-mod=readonly", "./testdata/"+tc.fixture).CombinedOutput()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, "%s", out)
			require.Contains(t, string(out), "cannot use legacy")
			require.Contains(t, string(out), tc.api)
			require.Contains(t, string(out), "wrong type for method")
		})
	}
}
