package middlewares

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestAuthRequestLifecycle exercises the actual Gin route and its standard handler.
func TestAuthRequestLifecycle(t *testing.T) {
	type identity struct {
		Principal
		CanRead bool
	}
	type marker struct{}
	for _, tc := range []struct {
		name, credential string
		want             int
		calls            int
	}{
		{"verified", "Bearer fixture", http.StatusOK, 1},
		{"case insensitive", "bearer fixture", http.StatusOK, 1},
		{"expired fixture", "Bearer expired", http.StatusUnauthorized, 1},
		{"wrong audience fixture", "Bearer wrong-audience", http.StatusUnauthorized, 1},
		{"missing", "", http.StatusUnauthorized, 0},
		{"no scheme", "fixture", http.StatusUnauthorized, 0},
		{"verifier failure", "Bearer unavailable", http.StatusServiceUnavailable, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			auth, err := NewAuth(func(ctx context.Context, token string) (identity, error) {
				calls++
				require.Equal(t, 42, ctx.Value(marker{}))
				switch token {
				case "fixture":
					return identity{Principal: Principal{Issuer: "fixture-issuer", Subject: "reader"}, CanRead: true}, nil
				case "unavailable":
					return identity{}, errors.New("private verifier details")
				default:
					return identity{}, fmt.Errorf("fixture policy: %w", ErrInvalidCredentials)
				}
			})
			require.NoError(t, err)
			router := gin.New()
			router.GET("/", auth.Middleware(), FromStd(func(w http.ResponseWriter, r *http.Request) {
				who, ok := auth.Principal(r.Context())
				require.True(t, ok)
				require.True(t, who.CanRead)
				require.Equal(t, "reader", who.Subject)
				require.Equal(t, "fixture-issuer", who.Issuer)
				w.WriteHeader(http.StatusOK)
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), marker{}, 42))
			if tc.credential != "" {
				req.Header.Set("Authorization", tc.credential)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.want, rec.Code)
			require.Equal(t, tc.calls, calls)
			require.Empty(t, rec.Body.String())
			if tc.want == http.StatusUnauthorized {
				require.Equal(t, "Bearer", rec.Header().Get("WWW-Authenticate"))
			} else {
				require.Empty(t, rec.Header().Get("WWW-Authenticate"))
			}
			_, ok := auth.Principal(req.Context())
			require.False(t, ok, "request values must not escape the derived context")
		})
	}
}

// TestCookieAuthAndBearerOutput covers injectable transport and preissued credentials.
func TestCookieAuthAndBearerOutput(t *testing.T) {
	auth, err := NewAuth(func(_ context.Context, token string) (Principal, error) {
		require.Equal(t, "issued.fixture", token)
		return Principal{Subject: "user"}, nil
	}, WithTokenSource(CookieToken("session")))
	require.NoError(t, err)
	router := gin.New()
	router.GET("/", auth.Middleware(), func(c *gin.Context) {
		user, ok := auth.Principal(c)
		require.True(t, ok)
		require.Equal(t, "user", user.Subject)
		require.NoError(t, SetBearerToken(c.Writer.Header(), "new.fixture"))
		c.Status(http.StatusNoContent)
	})
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: "session", Value: "issued.fixture"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	require.Equal(t, http.StatusNoContent, w.Code)
	require.Equal(t, "Bearer new.fixture", w.Header().Get("Authorization"))

	_, err = NewAuth[Principal](nil)
	require.Error(t, err)
	_, err = NewAuth(func(context.Context, string) (Principal, error) { return Principal{}, nil }, WithTokenSource(nil))
	require.Error(t, err)
	require.ErrorIs(t, SetBearerToken(nil, "issued.fixture"), ErrInvalidCredentials)
	require.ErrorIs(t, SetBearerToken(make(http.Header), ""), ErrInvalidCredentials)
}

// TestVerifierReceivesCancellation ensures callbacks see the original deadline/cancel signal.
func TestVerifierReceivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	auth, err := NewAuth(func(ctx context.Context, _ string) (Principal, error) {
		require.ErrorIs(t, ctx.Err(), context.Canceled)
		return Principal{}, ctx.Err()
	})
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	require.NoError(t, SetBearerToken(req.Header, "issued.fixture"))
	_, err = auth.Authenticate(req)
	require.ErrorIs(t, err, ErrVerifierUnavailable)
}

// TestConcurrentRequestValues verifies that simultaneous handlers get their own
// identity, correlation ID, logger, and lock while sharing one router.
func TestConcurrentRequestValues(t *testing.T) {
	auth, err := NewAuth(func(_ context.Context, token string) (Principal, error) {
		return Principal{Subject: token}, nil
	})
	require.NoError(t, err)
	type observed struct {
		subject   string
		requestID string
		logger    *slog.Logger
		lock      *sync.RWMutex
	}
	seen := make(chan observed, 2)
	finish := make(chan struct{})
	r := gin.New()
	r.Use(NewLoggerMiddleware(WithLogger(slog.New(slog.DiscardHandler))), LockableMw())
	r.GET("/", auth.Middleware(), FromStd(func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()
		p, _ := auth.Principal(ctx)
		lock, _ := GetLockFromCtx(ctx)
		seen <- observed{p.Subject, RequestID(ctx), GetLogger(ctx), lock}
		<-finish
		w.WriteHeader(http.StatusNoContent)
	}))
	var wg sync.WaitGroup
	for _, subject := range []string{"first", "second"} {
		wg.Go(func() {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+subject)
			r.ServeHTTP(httptest.NewRecorder(), req)
		})
	}
	first, second := <-seen, <-seen
	close(finish)
	wg.Wait()

	require.ElementsMatch(t, []string{"first", "second"}, []string{first.subject, second.subject})
	require.NotEmpty(t, first.requestID)
	require.NotEmpty(t, second.requestID)
	require.NotEqual(t, first.requestID, second.requestID)
	require.NotSame(t, first.logger, second.logger)
	require.NotNil(t, first.lock)
	require.NotNil(t, second.lock)
	require.NotSame(t, first.lock, second.lock)
}
