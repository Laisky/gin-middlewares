package middlewares

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gjwt "github.com/Laisky/go-utils/v7/jwt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// jwtFixtureContext creates an in-memory request and response for the public auth API.
func jwtFixtureContext(header string) (*gin.Context, *httptest.ResponseRecorder) {
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	if header != "" {
		ctx.Request.Header.Set("Authorization", header)
	}
	return ctx, response
}

// testES256Auth configures a real ES256 signer using deterministic test-only keys.
func testES256Auth(t *testing.T, scalar byte) *Auth {
	t.Helper()
	raw := make([]byte, 32)
	raw[len(raw)-1] = scalar
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	require.NoError(t, err)
	privateDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	implementation, err := gjwt.New(
		gjwt.WithSignMethod(gjwt.SignMethodES256),
		gjwt.WithPriKeyByte(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privateDER})),
		gjwt.WithPubKeyByte(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})),
	)
	require.NoError(t, err)
	auth, err := NewAuth(nil, WithAuthJWT(implementation))
	require.NoError(t, err)
	return auth
}

// TestAuthRealTokenContracts verifies claims, header format, and signed-token rejection through middleware.
func TestAuthRealTokenContracts(t *testing.T) {
	hs, err := NewAuth([]byte("test-only-hs256-key-A-000000000000000"))
	require.NoError(t, err)
	otherHS, err := NewAuth([]byte("test-only-hs256-key-B-000000000000000"))
	require.NoError(t, err)
	es := testES256Auth(t, 1)
	otherES := testES256Auth(t, 2)
	now := time.Now().Truncate(time.Second)
	valid := jwt.RegisteredClaims{
		Subject:   "fixture-user",
		Issuer:    "fixture-issuer",
		Audience:  jwt.ClaimStrings{"fixture-audience"},
		ID:        "fixture-token",
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		NotBefore: jwt.NewNumericDate(now.Add(-time.Hour)),
		IssuedAt:  jwt.NewNumericDate(now.Add(-time.Hour)),
	}

	for _, tt := range []struct {
		name                  string
		auth, wrongKey, other *Auth
	}{
		{name: "HS256", auth: hs, wrongKey: otherHS, other: es},
		{name: "ES256", auth: es, wrongKey: otherES, other: hs},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, writer := jwtFixtureContext("")
			token, err := tt.auth.SetAuthHeader(ctx, WithSetAuthHeaderClaim(&valid))
			require.NoError(t, err)
			require.NotEmpty(t, token)
			require.Equal(t, "Bearer "+token, writer.Header().Get("Authorization"))

			for _, variant := range []struct {
				name, header string
			}{
				{name: "raw", header: token},
				{name: "bearer", header: "Bearer " + token},
			} {
				t.Run(variant.name, func(t *testing.T) {
					ctx, _ := jwtFixtureContext(variant.header)
					var claims jwt.RegisteredClaims
					require.NoError(t, tt.auth.GetUserClaims(Ctx(ctx), &claims))
					require.Equal(t, valid, claims)
				})
			}

			t.Run("corrupted signed fixture", func(t *testing.T) {
				damaged := []byte(token)
				signature := strings.LastIndexByte(token, '.') + 1
				require.Positive(t, signature)
				require.Less(t, signature, len(damaged))
				if damaged[signature] == 'A' {
					damaged[signature] = 'B'
				} else {
					damaged[signature] = 'A'
				}
				ctx, _ := jwtFixtureContext("Bearer " + string(damaged))
				var unverified jwt.RegisteredClaims
				require.ErrorIs(t, tt.auth.GetUserClaims(Ctx(ctx), &unverified), jwt.ErrTokenSignatureInvalid)
			})

			expired := valid
			expired.ExpiresAt = jwt.NewNumericDate(now.Add(-30 * time.Minute))
			future := valid
			future.NotBefore = jwt.NewNumericDate(now.Add(30 * time.Minute))
			for _, tc := range []struct {
				name   string
				signer *Auth
				claims jwt.RegisteredClaims
				want   error
			}{
				{name: "different signing key", signer: tt.wrongKey, claims: valid},
				{name: "different configured algorithm", signer: tt.other, claims: valid},
				{name: "expired", signer: tt.auth, claims: expired, want: jwt.ErrTokenExpired},
				{name: "not valid yet", signer: tt.auth, claims: future, want: jwt.ErrTokenNotValidYet},
			} {
				t.Run(tc.name, func(t *testing.T) {
					token, err := tc.signer.Sign(&tc.claims)
					require.NoError(t, err)
					ctx, _ := jwtFixtureContext("Bearer " + token)
					var unverified jwt.RegisteredClaims
					err = tt.auth.GetUserClaims(Ctx(ctx), &unverified)
					require.Error(t, err)
					if tc.want != nil {
						require.ErrorIs(t, err, tc.want)
					}
				})
			}
		})
	}
}

// TestAuthUnsupportedBuiltinJWTDispatch verifies unsupported options do not enable new JWT modes.
func TestAuthUnsupportedBuiltinJWTDispatch(t *testing.T) {
	defaultAuth, err := NewAuth([]byte("test-only-hs256-key-A-000000000000000"))
	require.NoError(t, err)
	claims := jwt.RegisteredClaims{Subject: "fixture-user"}
	supportedToken, err := defaultAuth.Sign(&claims)
	require.NoError(t, err)

	for _, method := range []jwt.SigningMethod{gjwt.SignMethodRS256, jwt.SigningMethodNone} {
		t.Run(method.Alg(), func(t *testing.T) {
			implementation, err := gjwt.New(gjwt.WithSignMethod(method))
			require.NoError(t, err)
			auth, err := NewAuth(nil, WithAuthJWT(implementation))
			require.NoError(t, err)

			token, err := auth.Sign(&claims)
			require.ErrorContains(t, err, "unknown signmethod")
			require.Empty(t, token)
			ctx, _ := jwtFixtureContext("Bearer " + supportedToken)
			var unverified jwt.RegisteredClaims
			require.ErrorContains(t, auth.GetUserClaims(Ctx(ctx), &unverified), "unknown sign method")
		})
	}
}
