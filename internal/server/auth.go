package server

import (
	"context"
	"github.com/auth0/go-jwt-middleware/v2/jwks"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type claims struct {
	Scope       string   `json:"scope"`
	Permissions []string `json:"permissions"`
}

func (*claims) Validate(context.Context) error { return nil }

func Verifier(c Config) (auth.TokenVerifier, error) {
	issuer, _ := url.Parse(c.Issuer)
	keys := jwks.NewCachingProvider(issuer, time.Minute, jwks.WithCustomJWKSURI(issuer.ResolveReference(&url.URL{Path: "/.well-known/jwks.json"})), jwks.WithCustomClient(&http.Client{Timeout: 3 * time.Second}))
	v, e := validator.New(keys.KeyFunc, validator.RS256, c.Issuer, []string{c.Resource}, validator.WithCustomClaims(func() validator.CustomClaims { return &claims{} }), validator.WithAllowedClockSkew(5*time.Second))
	if e != nil {
		return nil, e
	}
	return FromValidator(c, v), nil
}
func FromValidator(c Config, v *validator.Validator) auth.TokenVerifier {
	return func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		if len(token) > 8192 {
			return nil, auth.ErrInvalidToken
		}
		result, e := v.ValidateToken(ctx, token)
		if e != nil {
			return nil, auth.ErrInvalidToken
		}
		cl, ok := result.(*validator.ValidatedClaims)
		if !ok || cl.RegisteredClaims.Subject != c.Subject || cl.RegisteredClaims.Expiry == 0 || cl.RegisteredClaims.IssuedAt == 0 {
			return nil, auth.ErrInvalidToken
		}
		extra, ok := cl.CustomClaims.(*claims)
		if !ok {
			return nil, auth.ErrInvalidToken
		}
		scopes := strings.Fields(extra.Scope)
		// Authorize the scopes delegated to this token, not all permissions held by the user.
		return &auth.TokenInfo{UserID: cl.RegisteredClaims.Subject, Expiration: time.Unix(cl.RegisteredClaims.Expiry, 0), Scopes: scopes}, nil
	}
}
