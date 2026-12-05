package middlewares

import (
	"context"
	"sync"

	"github.com/Laisky/errors/v2"
	"github.com/gin-gonic/gin"
)

type requestLockKey struct{}

// LockableMw attaches a mutex for a request and any standard handlers it calls.
func LockableMw() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c == nil || c.Request == nil {
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(Ctx(c), requestLockKey{}, &sync.RWMutex{}))
		c.Next()
	}
}

// GetLockFromCtx finds the request mutex attached by LockableMw.
func GetLockFromCtx(ctx context.Context) (*sync.RWMutex, error) {
	lock, ok := standardContext(ctx).Value(requestLockKey{}).(*sync.RWMutex)
	if !ok || lock == nil {
		return nil, errors.New("request lock not found; install LockableMw")
	}
	return lock, nil
}

// CtxLock lock the lock in gin context
func CtxLock(ctx context.Context) error {
	lock, err := GetLockFromCtx(ctx)
	if err != nil {
		return errors.Wrap(err, "get lock from ctx")
	}

	lock.Lock()
	return nil
}

// CtxUnlock unlock the lock in gin context
func CtxUnlock(ctx context.Context) error {
	lock, err := GetLockFromCtx(ctx)
	if err != nil {
		return errors.Wrap(err, "get lock from ctx")
	}

	lock.Unlock()
	return nil
}

// CtxRLock lock the lock in gin context
func CtxRLock(ctx context.Context) error {
	lock, err := GetLockFromCtx(ctx)
	if err != nil {
		return errors.Wrap(err, "get lock from ctx")
	}

	lock.RLock()
	return nil
}

// CtxRUnlock unlock the lock in gin context
func CtxRUnlock(ctx context.Context) error {
	lock, err := GetLockFromCtx(ctx)
	if err != nil {
		return errors.Wrap(err, "get lock from ctx")
	}

	lock.RUnlock()
	return nil
}
