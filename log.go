package middlewares

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

type requestLoggerKey struct{}

type loggerOptions struct {
	logger *slog.Logger
	level  slog.Level
	color  bool
}

// LoggerMwOptFunc configures an access-logging middleware instance.
type LoggerMwOptFunc func(*loggerOptions)

// WithLogger supplies the application logger, including its handler and sinks.
func WithLogger(logger *slog.Logger) LoggerMwOptFunc {
	return func(o *loggerOptions) { o.logger = logger }
}

// WithLevel sets the access-log event level; it does not change handler policy.
func WithLevel(level slog.Level) LoggerMwOptFunc {
	return func(o *loggerOptions) { o.level = level }
}

// WithLoggerMwColored enables human-readable status colors. Backends may
// escape control characters when producing structured output.
func WithLoggerMwColored() LoggerMwOptFunc {
	return func(o *loggerOptions) { o.color = true }
}

// LoggerFromContext looks up the request logger without consulting global state.
func LoggerFromContext(ctx context.Context) (*slog.Logger, bool) {
	logger, ok := standardContext(ctx).Value(requestLoggerKey{}).(*slog.Logger)
	return logger, ok && logger != nil
}

// GetLogger returns the request logger or the application-configured slog default.
func GetLogger(ctx context.Context) *slog.Logger {
	if logger, ok := LoggerFromContext(ctx); ok {
		return logger
	}
	return slog.Default()
}

// SetLogger derives a standard context with logger. For Gin callers it also
// installs that context on the request; the Gin key map is never used.
func SetLogger(ctx context.Context, logger *slog.Logger) context.Context {
	var c, _ = ctx.(*gin.Context)
	ctx = standardContext(ctx)
	if logger == nil {
		return ctx
	}
	ctx = context.WithValue(ctx, requestLoggerKey{}, logger)
	if c != nil && c.Request != nil {
		c.Request = c.Request.WithContext(ctx)
	}
	return ctx
}

// NewLoggerMiddleware adds request-scoped logging and emits one access record
// after the handler chain. It never logs query strings, request/response bodies,
// or authentication headers.
func NewLoggerMiddleware(options ...LoggerMwOptFunc) gin.HandlerFunc {
	opt := loggerOptions{level: slog.LevelDebug}
	for _, apply := range options {
		apply(&opt)
	}
	return func(c *gin.Context) {
		if c == nil || c.Request == nil || c.Writer == nil {
			return
		}
		start := time.Now()
		req := c.Request
		ctx := req.Context()
		id := RequestID(ctx)
		if id == "" {
			id = newRequestID()
			ctx = context.WithValue(ctx, requestIDKey{}, id)
		}
		c.Header(RequestIDHeader, id)

		logger, ok := LoggerFromContext(ctx)
		if !ok {
			logger = opt.logger
			if logger == nil {
				logger = slog.Default()
			}
		}
		// Use route templates, not arbitrary path segments. In particular an
		// unmatched URL is not safe to treat as a structured log field.
		route := c.FullPath()
		if route == "" {
			route = "(unmatched)"
		}
		fields := []any{
			slog.String("method", req.Method),
			slog.String("route", route),
			slog.String("request_id", id),
			slog.String("remote", req.RemoteAddr),
			slog.String("host", req.Host),
		}
		if tid := TraceID(ctx); tid != "" {
			fields = append(fields, slog.String("trace_id", tid))
		}
		if takesRequestBody(req.Method) && req.ContentLength >= 0 {
			fields = append(fields, slog.Int64("request_size", req.ContentLength))
		}
		logger = logger.With(fields...)
		ctx = context.WithValue(ctx, requestLoggerKey{}, logger)
		c.Request = req.WithContext(ctx)
		c.Next()

		// A handler may enrich the logger or request context before completion.
		ctx = Ctx(c)
		if current, ok := LoggerFromContext(ctx); ok {
			logger = current
		}
		if logger.Enabled(ctx, opt.level) {
			code := c.Writer.Status()
			logger.LogAttrs(ctx, opt.level, statusMessage(code, req.Method, opt.color),
				slog.Int("status", code),
				slog.Duration("duration", time.Since(start)),
				slog.Int("response_size", max(0, c.Writer.Size())))
		}
	}
}

// takesRequestBody reports whether to include the request payload size.
func takesRequestBody(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// statusMessage formats the optional terminal-friendly access log message.
func statusMessage(code int, method string, color bool) string {
	message := strconv.Itoa(code) + " " + method
	if !color {
		return message
	}
	prefix := "\x1b[36m"
	switch code / 100 {
	case 2:
		prefix = "\x1b[32m"
	case 4:
		prefix = "\x1b[33m"
	case 5:
		prefix = "\x1b[31m"
	}
	return prefix + message + "\x1b[0m"
}
