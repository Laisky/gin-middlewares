// Package performance compares equivalent released-v8 and proposed-v9 requests.
package performance

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	v8 "github.com/Laisky/gin-middlewares/v8"
	v9 "github.com/Laisky/gin-middlewares/v9"
	legacylog "github.com/Laisky/go-utils/v7/log"
	zap "github.com/Laisky/zap"
	"github.com/Laisky/zap/zapcore"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const key = "local-performance-fixture-key-not-used-by-any-service"

var cases = []string{"router", "log-filtered", "log-json", "cookie-lock", "protected-json"}

// fixture configures an equivalent route, sink and signed input for both majors.
func fixture(tb testing.TB, version, scenario string) (http.Handler, string) {
	tb.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	var token string
	useLog := scenario == "log-filtered" || scenario == "log-json" || scenario == "protected-json"
	enabled := scenario != "log-filtered"
	lock := scenario == "cookie-lock" || scenario == "protected-json"

	var chain []gin.HandlerFunc
	if version == "v8" {
		if useLog {
			l, err := legacylog.NewWithName("fixture", legacylog.LevelInfo, zap.WrapCore(func(zapcore.Core) zapcore.Core {
				return zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(io.Discard), zapcore.InfoLevel)
			}))
			if err != nil {
				tb.Fatal(err)
			}
			level := legacylog.LevelDebug
			if enabled {
				level = legacylog.LevelInfo
			}
			chain = append(chain, v8.NewLoggerMiddleware(v8.WithLogger(l), v8.WithLevel(level.String())))
		}
		if lock {
			chain = append(chain, v8.LockableMw())
		}
		if scenario == "protected-json" {
			auth, err := v8.NewAuth([]byte(key))
			if err != nil {
				tb.Fatal(err)
			}
			token, err = auth.Sign(jwt.RegisteredClaims{Subject: "bench", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))})
			if err != nil {
				tb.Fatal(err)
			}
			chain = append(chain, func(c *gin.Context) {
				var claims jwt.RegisteredClaims
				if err := auth.GetUserClaims(c, &claims); err != nil || claims.Subject != "bench" {
					c.AbortWithStatus(http.StatusUnauthorized)
					return
				}
				c.Next()
			})
		}
		chain = append(chain, func(c *gin.Context) {
			if scenario == "cookie-lock" {
				ctx := v8.Ctx(c)
				if v8.CtxLock(ctx) != nil || v8.SetCookie(c, "fixture", "value") != nil || v8.CtxUnlock(ctx) != nil {
					c.Status(http.StatusInternalServerError)
					return
				}
			}
			c.Status(http.StatusNoContent)
		})
	} else {
		if useLog {
			l := slog.New(slog.NewJSONHandler(io.Discard, nil))
			level := slog.LevelDebug
			if enabled {
				level = slog.LevelInfo
			}
			chain = append(chain, v9.NewLoggerMiddleware(v9.WithLogger(l), v9.WithLevel(level)))
		}
		if lock {
			chain = append(chain, v9.LockableMw())
		}
		if scenario == "protected-json" {
			var err error
			token, err = jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "bench", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte(key))
			if err != nil {
				tb.Fatal(err)
			}
			parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
			secret := []byte(key)
			auth, err := v9.NewAuth(func(_ context.Context, s string) (v9.Principal, error) {
				var claims jwt.RegisteredClaims
				_, err := parser.ParseWithClaims(s, &claims, func(*jwt.Token) (any, error) { return secret, nil })
				if err != nil || claims.Subject != "bench" {
					return v9.Principal{}, v9.ErrInvalidCredentials
				}
				return v9.Principal{Subject: claims.Subject}, nil
			})
			if err != nil {
				tb.Fatal(err)
			}
			chain = append(chain, auth.Middleware())
			chain = append(chain, func(c *gin.Context) {
				p, ok := auth.Principal(c)
				if !ok || p.Subject != "bench" {
					c.AbortWithStatus(http.StatusUnauthorized)
					return
				}
				c.Next()
			})
		}
		chain = append(chain, func(c *gin.Context) {
			if scenario == "cookie-lock" {
				ctx := v9.Ctx(c)
				if v9.CtxLock(ctx) != nil || v9.SetCookie(c, "fixture", "value") != nil || v9.CtxUnlock(ctx) != nil {
					c.Status(http.StatusInternalServerError)
					return
				}
			}
			c.Status(http.StatusNoContent)
		})
	}
	r.GET("/fixture/:name", chain...)
	return r, token
}

// BenchmarkRequest compares the real Gin route with equivalent successful requests.
func BenchmarkRequest(b *testing.B) {
	for _, scenario := range cases {
		for _, version := range []string{"v8", "v9"} {
			b.Run("scenario="+scenario+"/version="+version, func(b *testing.B) {
				router, token := fixture(b, version, scenario)
				r := httptest.NewRequest(http.MethodGet, "/fixture/test?next=home", nil)
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				b.ReportAllocs()
				for b.Loop() {
					w := httptest.NewRecorder()
					router.ServeHTTP(w, r)
					if w.Code != http.StatusNoContent {
						b.Fatalf("unexpected result %d", w.Code)
					}
				}
			})
		}
	}
}

// TestLoopback measures latency and throughput on a local persistent-connection workload.
func TestLoopback(t *testing.T) {
	if os.Getenv("RUN_LOOPBACK_PERF") == "" {
		t.Skip("set RUN_LOOPBACK_PERF=1")
	}
	const workers, iterations, warmup = 16, 500, 100
	for _, scenario := range []string{"log-json", "protected-json"} {
		for _, version := range []string{"v8", "v9"} {
			router, token := fixture(t, version, scenario)
			server := httptest.NewServer(router)
			client := server.Client()
			request := func() error {
				r, err := http.NewRequest(http.MethodGet, server.URL+"/fixture/test?next=home", nil)
				if err != nil {
					return err
				}
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				resp, err := client.Do(r)
				if err != nil {
					return err
				}
				if err := resp.Body.Close(); err != nil {
					return err
				}
				if resp.StatusCode != http.StatusNoContent {
					return fmt.Errorf("unexpected result %d", resp.StatusCode)
				}
				return nil
			}
			for range warmup {
				if err := request(); err != nil {
					t.Fatal(err)
				}
			}
			latencies := make([]time.Duration, workers*iterations)
			failures := make(chan error, workers)
			start := time.Now()
			var wg sync.WaitGroup
			for n := range workers {
				wg.Go(func() {
					for i := range iterations {
						begin := time.Now()
						if err := request(); err != nil {
							failures <- err
							return
						}
						latencies[n*iterations+i] = time.Since(begin)
					}
				})
			}
			wg.Wait()
			elapsed := time.Since(start)
			close(failures)
			server.Close()
			for err := range failures {
				t.Fatal(err)
			}
			slices.Sort(latencies)
			t.Logf("%s %s requests=%d rps=%.0f p50=%v p95=%v p99=%v", scenario, version, len(latencies), float64(len(latencies))/elapsed.Seconds(), latencies[len(latencies)*50/100], latencies[len(latencies)*95/100], latencies[len(latencies)*99/100])
		}
	}
}
