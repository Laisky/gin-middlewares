package middlewares

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// ErrInvalidCredentials signals absent, invalid, or unacceptable credentials.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrVerifierUnavailable signals a verifier failure, not a rejected credential.
var ErrVerifierUnavailable = errors.New("credential verifier unavailable")

// Principal is a minimal verified identity. Applications needing roles or
// provider-specific claims can choose their own typed principal instead.
type Principal struct {
	Issuer  string
	Subject string
}

// VerifyTokenFunc verifies a credential according to application policy and
// returns a typed identity. Wrap ErrInvalidCredentials for rejected credentials;
// other errors are treated as verifier failures. Do not return a raw token.
type VerifyTokenFunc[P any] func(context.Context, string) (P, error)

// TokenSource extracts a credential without authenticating it.
type TokenSource func(*http.Request) (string, error)

type authOptions struct {
	source    TokenSource
	challenge bool
}

// AuthOption configures a verifier's HTTP transport.
type AuthOption func(*authOptions)

// WithTokenSource replaces Bearer-header extraction with an explicit source,
// such as a named cookie. It never falls back to an alternate source.
func WithTokenSource(source TokenSource) AuthOption {
	return func(o *authOptions) { o.source, o.challenge = source, false }
}

// Auth binds an HTTP credential source to a typed application verifier.
type Auth[P any] struct {
	source    TokenSource
	verify    VerifyTokenFunc[P]
	challenge bool
}

// NewAuth constructs an authentication boundary. A verifier is mandatory;
// middleware never creates a default key, issuer, or signing implementation.
func NewAuth[P any](verify VerifyTokenFunc[P], options ...AuthOption) (*Auth[P], error) {
	if verify == nil {
		return nil, errors.New("configure middleware authentication: verifier is required")
	}
	o := authOptions{source: BearerToken, challenge: true}
	for _, apply := range options {
		if apply != nil {
			apply(&o)
		}
	}
	if o.source == nil {
		return nil, errors.New("configure middleware authentication: token source is required")
	}
	return &Auth[P]{source: o.source, verify: verify, challenge: o.challenge}, nil
}

// BearerToken reads a single Authorization header with a Bearer scheme.
func BearerToken(r *http.Request) (string, error) {
	if r == nil {
		return "", ErrInvalidCredentials
	}
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return "", ErrInvalidCredentials
	}
	header := strings.TrimSpace(values[0])
	scheme, value, ok := strings.Cut(header, " ")
	token := strings.TrimLeft(value, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !validBearerToken(token) {
		return "", ErrInvalidCredentials
	}
	return token, nil
}

// validBearerToken accepts RFC 6750 b64token characters with optional
// terminal padding. Token format and cryptographic validity are not inferred.
func validBearerToken(token string) bool {
	n := 0
	for ; n < len(token); n++ {
		c := token[n]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case c == '-', c == '.', c == '_', c == '~', c == '+', c == '/':
		default:
			goto padding
		}
	}
padding:
	if n == 0 {
		return false
	}
	for ; n < len(token); n++ {
		if token[n] != '=' {
			return false
		}
	}
	return true
}

// CookieToken creates an explicitly configured named-cookie credential source.
func CookieToken(name string) TokenSource {
	return func(r *http.Request) (string, error) {
		if r == nil || name == "" {
			return "", ErrInvalidCredentials
		}
		cookie, err := r.Cookie(name)
		if err != nil || cookie.Value == "" {
			return "", ErrInvalidCredentials
		}
		return cookie.Value, nil
	}
}

// SetBearerToken writes a previously issued token to an HTTP header. Issuance
// itself belongs to the application.
func SetBearerToken(header http.Header, token string) error {
	if header == nil || !validBearerToken(token) {
		return ErrInvalidCredentials
	}
	header.Set("Authorization", "Bearer "+token)
	return nil
}

// Authenticate verifies the credential of r and returns its typed identity.
// Operational callback errors match ErrVerifierUnavailable and retain their cause.
// The cause is for internal diagnostics only and may contain sensitive details.
// Authenticate does not change the request.
func (a *Auth[P]) Authenticate(r *http.Request) (P, error) {
	var zero P
	if r == nil {
		return zero, ErrInvalidCredentials
	}
	if a == nil || a.source == nil || a.verify == nil {
		return zero, ErrVerifierUnavailable
	}
	token, err := a.source(r)
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		return zero, ErrInvalidCredentials
	case err != nil:
		return zero, errors.Join(ErrVerifierUnavailable, err)
	case token == "":
		return zero, ErrInvalidCredentials
	}
	principal, err := a.verify(r.Context(), token)
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		return zero, ErrInvalidCredentials
	case err != nil:
		return zero, errors.Join(ErrVerifierUnavailable, err)
	default:
		return principal, nil
	}
}

type principalValue[P any] struct {
	value P
}

// Principal retrieves the verified principal installed by this authenticator.
func (a *Auth[P]) Principal(ctx context.Context) (P, bool) {
	p, ok := standardContext(ctx).Value(a).(principalValue[P])
	return p.value, ok
}

// Middleware protects a route and publishes the verified identity on the
// request context. Authorization is a separate application policy.
// It never sends operational callback error details to the client.
func (a *Auth[P]) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c == nil {
			return
		}
		principal, err := a.Authenticate(c.Request)
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			if a != nil && a.challenge {
				c.Header("WWW-Authenticate", "Bearer")
			}
			c.AbortWithStatus(http.StatusUnauthorized)
		case err != nil:
			c.AbortWithStatus(http.StatusServiceUnavailable)
		default:
			ctx := context.WithValue(Ctx(c), a, principalValue[P]{value: principal})
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		}
	}
}
