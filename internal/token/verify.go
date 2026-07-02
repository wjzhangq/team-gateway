package token

import (
	"crypto"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Verify parses and validates a token against the active public key. It is
// used by the optional /team/introspect endpoint (design D4). Offline backends
// don't need this — they verify against JWKS themselves.
func (s *Signer) Verify(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != s.method.Alg() {
			return nil, errors.New("unexpected signing method")
		}
		pub, ok := s.priv.Public().(crypto.PublicKey)
		if !ok {
			return nil, errors.New("no public key")
		}
		return pub, nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// IntrospectResult is the /team/introspect response shape (design D4).
type IntrospectResult struct {
	Active bool   `json:"active"`
	Sub    string `json:"sub,omitempty"`
	Aud    string `json:"aud,omitempty"`
	Exp    int64  `json:"exp,omitempty"`
}

// Introspect validates a token and reports whether it is currently active.
func (s *Signer) Introspect(tokenStr string) IntrospectResult {
	claims, err := s.Verify(tokenStr)
	if err != nil {
		return IntrospectResult{Active: false}
	}
	var aud string
	if len(claims.Audience) > 0 {
		aud = claims.Audience[0]
	}
	var exp int64
	if claims.ExpiresAt != nil {
		exp = claims.ExpiresAt.Unix()
	}
	active := claims.ExpiresAt != nil && claims.ExpiresAt.After(time.Now())
	return IntrospectResult{Active: active, Sub: claims.Subject, Aud: aud, Exp: exp}
}
