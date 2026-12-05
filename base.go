// Package middlewares provides reusable Gin middleware.
package middlewares

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Ctx returns the standard request context. It never embeds the pooled Gin context.
func Ctx(c *gin.Context) context.Context {
	if c == nil || c.Request == nil {
		return context.Background()
	}
	return c.Request.Context()
}

// standardContext normalizes callers passing either a standard or Gin context.
func standardContext(ctx context.Context) context.Context {
	if c, ok := ctx.(*gin.Context); ok {
		return Ctx(c)
	}
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// BackgroundCtx detaches request cancellation while copying only observability
// values. It does not retain credentials, principal, a lock, or a Gin context.
func BackgroundCtx(c *gin.Context) context.Context {
	src := Ctx(c)
	dst := context.Background()
	if logger, ok := LoggerFromContext(src); ok {
		dst = SetLogger(dst, logger)
	}
	return copyCorrelation(dst, src)
}

// FromStd adapts a standard handler without modifying its request or context.
func FromStd(handler http.HandlerFunc) gin.HandlerFunc {
	return gin.WrapF(handler)
}
