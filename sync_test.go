package middlewares

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLockableMw(t *testing.T) {
	gctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	gctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	mw := LockableMw()
	mw(gctx)

	lock, err := GetLockFromCtx(gctx)
	require.NoError(t, err)
	require.NotNil(t, lock)
	standard, err := GetLockFromCtx(Ctx(gctx))
	require.NoError(t, err)
	require.Same(t, lock, standard)
}

func TestGetLockFromCtx(t *testing.T) {
	t.Run("nil context", func(t *testing.T) {
		lock, err := GetLockFromCtx(nil)
		require.Error(t, err)
		require.Nil(t, lock)
	})

	t.Run("non-gin context", func(t *testing.T) {
		ctx := context.Background()
		lock, err := GetLockFromCtx(ctx)
		require.Error(t, err)
		require.Nil(t, lock)
	})

	t.Run("gin context without lock", func(t *testing.T) {
		gctx := &gin.Context{}
		lock, err := GetLockFromCtx(gctx)
		require.Error(t, err)
		require.Nil(t, lock)
	})

	t.Run("valid gin context with lock", func(t *testing.T) {
		gctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		gctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		mw := LockableMw()
		mw(gctx)

		lock, err := GetLockFromCtx(gctx)
		require.NoError(t, err)
		require.NotNil(t, lock)
		standard, err := GetLockFromCtx(Ctx(gctx))
		require.NoError(t, err)
		require.Same(t, lock, standard)
	})
}

func TestLockOperations(t *testing.T) {
	gctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	gctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	mw := LockableMw()
	mw(gctx)

	t.Run("write lock operations", func(t *testing.T) {
		require.NoError(t, CtxLock(gctx))
		require.NoError(t, CtxUnlock(gctx))
	})

	t.Run("read lock operations", func(t *testing.T) {
		require.NoError(t, CtxRLock(gctx))
		require.NoError(t, CtxRUnlock(gctx))
	})

	t.Run("lock operations with nil context", func(t *testing.T) {
		require.Error(t, CtxLock(nil))
		require.Error(t, CtxUnlock(nil))
		require.Error(t, CtxRLock(nil))
		require.Error(t, CtxRUnlock(nil))
	})

}
