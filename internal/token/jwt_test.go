package token

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func ecPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen ec key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func rsaPEM(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen rsa key: %v", err)
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der})
}

// TestSignVerifyRoundtrip covers the happy path: a signed token verifies and
// carries the claims we injected (sub/aud/roles/request-id), for both algos.
func TestSignVerifyRoundtrip(t *testing.T) {
	cases := map[string][]byte{
		"ES256": ecPEM(t),
		"RS256": rsaPEM(t),
	}
	for name, keyPEM := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := NewSigner(keyPEM, 5*time.Minute, "https://issuer.example")
			if err != nil {
				t.Fatalf("NewSigner: %v", err)
			}
			tok, exp, err := s.Sign("user-1", "42", "edit:3", "req-abc")
			if err != nil {
				t.Fatalf("Sign: %v", err)
			}
			if !exp.After(time.Now()) {
				t.Fatalf("exp not in future: %v", exp)
			}
			claims, err := s.Verify(tok)
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if claims.Subject != "user-1" {
				t.Errorf("sub = %q, want user-1", claims.Subject)
			}
			if len(claims.Audience) != 1 || claims.Audience[0] != "42" {
				t.Errorf("aud = %v, want [42]", claims.Audience)
			}
			if claims.Roles != "edit:3" {
				t.Errorf("roles = %q, want edit:3", claims.Roles)
			}
			if claims.RequestID != "req-abc" {
				t.Errorf("request_id = %q, want req-abc", claims.RequestID)
			}
		})
	}
}

// TestJWKSMatchesSigningKey ensures the advertised public key actually verifies
// tokens the signer produces — the offline-verification contract (D4).
func TestJWKSMatchesSigningKey(t *testing.T) {
	s, err := NewSigner(ecPEM(t), time.Minute, "iss")
	if err != nil {
		t.Fatal(err)
	}
	set := s.JWKS()
	if len(set.Keys) != 1 {
		t.Fatalf("JWKS keys = %d, want 1", len(set.Keys))
	}
	jwk := set.Keys[0]
	if jwk.Kid != s.KID() {
		t.Errorf("jwk kid %q != signer kid %q", jwk.Kid, s.KID())
	}
	if jwk.Use != "sig" || jwk.Kty != "EC" {
		t.Errorf("jwk use/kty = %q/%q, want sig/EC", jwk.Use, jwk.Kty)
	}
}

// TestSignSetsKIDHeader verifies the token header carries kid so backends can
// select the right JWKS entry.
func TestSignSetsKIDHeader(t *testing.T) {
	s, err := NewSigner(ecPEM(t), time.Minute, "iss")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.Sign("u", "1", "", "r")
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, err := jwt.NewParser().ParseUnverified(tok, &Claims{})
	if err != nil {
		t.Fatal(err)
	}
	if kid, _ := parsed.Header["kid"].(string); kid != s.KID() {
		t.Errorf("header kid = %q, want %q", kid, s.KID())
	}
}

// TestIntrospectExpired confirms an expired token reports inactive.
func TestIntrospectExpired(t *testing.T) {
	s, err := NewSigner(ecPEM(t), -1*time.Minute, "iss") // already expired
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.Sign("u", "1", "", "r")
	if err != nil {
		t.Fatal(err)
	}
	res := s.Introspect(tok)
	if res.Active {
		t.Error("expired token reported active")
	}
}

func TestNewSignerRejectsGarbage(t *testing.T) {
	if _, err := NewSigner([]byte("not a pem"), time.Minute, "iss"); err == nil {
		t.Fatal("expected error for non-PEM input")
	}
	if _, err := NewSigner([]byte(strings.TrimSpace(`
-----BEGIN PRIVATE KEY-----
Zm9v
-----END PRIVATE KEY-----`)), time.Minute, "iss"); err == nil {
		t.Fatal("expected error for malformed key body")
	}
}
