package middlewares

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/Laisky/errors/v2"
	ginprometheus "github.com/Laisky/go-gin-prometheus"
	"github.com/Laisky/pprof"
	"github.com/gin-gonic/gin"
)

var (
	defaultMetricAddr = "localhost:8080"
	// defaultMetricPath      = "/metrics"
	defaultPProfPath       = "/pprof"
	defaultMetricGraceWait = 1 * time.Second
)

// metricOption metric option argument
type metricOption struct {
	addr, pprofPath string
	graceWait       time.Duration
	boundedLabels   bool
	metricHosts     []string
}

// newMetricOption create new default option
func newMetricOption() *metricOption {
	return &metricOption{
		addr:      defaultMetricAddr,
		pprofPath: defaultPProfPath,
		graceWait: defaultMetricGraceWait,
	}
}

// MetricsOptFunc option of metrics
type MetricsOptFunc func(*metricOption) error

// WithMetricAddr set option addr
func WithMetricAddr(addr string) MetricsOptFunc {
	return func(opt *metricOption) error {
		opt.addr = addr
		return nil
	}
}

// WithMetricGraceWait set wating time after graceful shutdown
func WithMetricGraceWait(wait time.Duration) MetricsOptFunc {
	return func(opt *metricOption) error {
		opt.graceWait = wait
		return nil
	}
}

// WithPprofPath set option pprofPath
func WithPprofPath(path string) MetricsOptFunc {
	return func(opt *metricOption) error {
		opt.pprofPath = path
		return nil
	}
}

// WithBoundedRequestLabels opts into route-template URLs, bounded HTTP methods,
// and the given explicit virtual-host allowlist. Unknown host labels become
// other; without this option historical metrics labels are unchanged.
func WithBoundedRequestLabels(allowedHosts ...string) MetricsOptFunc {
	hosts := append([]string(nil), allowedHosts...)
	return func(opt *metricOption) error {
		opt.boundedLabels = true
		opt.metricHosts = hosts
		return nil
	}
}

// EnableMetric enable metrics for exsits gin server
func EnableMetric(srv gin.IRouter, options ...MetricsOptFunc) (err error) {
	opt := newMetricOption()
	for _, optf := range options {
		if err = optf(opt); err != nil {
			return errors.Wrap(err, "set option")
		}
	}

	if srv == nil {
		return errors.New("gin router is nil")
	}

	pprof.Register(srv, opt.pprofPath)
	bindPrometheus(srv, opt)
	return nil
}

// NewHTTPMetricSrv start new gin server with metrics api
func NewHTTPMetricSrv(ctx context.Context, options ...MetricsOptFunc) (srv *http.Server, err error) {
	if ctx == nil {
		return nil, errors.New("metrics lifecycle context is required")
	}
	opt := newMetricOption()
	for _, optf := range options {
		if err = optf(opt); err != nil {
			return nil, errors.Wrap(err, "set option")
		}
	}

	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	srv = &http.Server{
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 30 * time.Second,
		Addr:              opt.addr,
		Handler:           router,
	}

	if err = EnableMetric(router, options...); err != nil {
		return nil, errors.Wrap(err, "enable metric")
	}
	logger := GetLogger(ctx)
	go func() {
		<-ctx.Done()
		logger.InfoContext(ctx, "got signal to shutdown metric server")

		shutdownCtx := context.WithoutCancel(ctx)
		timingCtx, cancel := context.WithTimeout(shutdownCtx, opt.graceWait)
		defer cancel()
		if err := srv.Shutdown(timingCtx); err != nil {
			logger.LogAttrs(timingCtx, slog.LevelError, "shutdown metrics server", slog.Any("error", err), slog.String("addr", opt.addr))
		}
	}()

	return
}

// BindPrometheus bind prometheus endpoint.
func BindPrometheus(s gin.IRouter) {
	bindPrometheus(s, newMetricOption())
}

func bindPrometheus(s gin.IRouter, opt *metricOption) {
	if s == nil {
		return
	}
	p := ginprometheus.NewPrometheus("gin")
	if opt.boundedLabels {
		p.UseBoundedRequestLabels(opt.metricHosts...)
	}
	p.Use(s)
}
