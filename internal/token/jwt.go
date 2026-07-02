// Package token signs short-lived service JWTs and exposes the public JWKS.
//
// Per design D2/D4/D10: the signing key comes from env (static), rotation is
// "edit env + restart" (hard cutover), not runtime dual-kid rotation. The JWKS
// format supports multiple kids but in practice exposes the single active key.
package token

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims is the short-lived token payload injected on allow.
type Claims struct {
	Roles     string `json:"roles,omitempty"` // perm_bits / role names (rbac only)
	RequestID string `json:"request_id,omitempty"`
	jwt.RegisteredClaims
}

// Signer holds the loaded private key and derived JWKS.
type Signer struct {
	method jwt.SigningMethod
	priv   crypto.Signer
	kid    string
	ttl    time.Duration
	issuer string
}

// NewSigner parses a PEM private key (RSA or EC) from env and derives a stable kid.
func NewSigner(pemBytes []byte, ttl time.Duration, issuer string) (*Signer, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("JWT_SIGNING_KEY: no PEM block found")
	}

	priv, method, err := parsePrivateKey(block)
	if err != nil {
		return nil, err
	}

	kid, err := deriveKID(priv.Public())
	if err != nil {
		return nil, err
	}

	return &Signer{method: method, priv: priv, kid: kid, ttl: ttl, issuer: issuer}, nil
}

func parsePrivateKey(block *pem.Block) (crypto.Signer, jwt.SigningMethod, error) {
	// Try PKCS8 first (covers both RSA and EC), then fall back to type-specific.
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		switch k := key.(type) {
		case *rsa.PrivateKey:
			return k, jwt.SigningMethodRS256, nil
		case *ecdsa.PrivateKey:
			return k, ecMethod(k), nil
		default:
			return nil, nil, fmt.Errorf("unsupported PKCS8 key type %T", key)
		}
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, jwt.SigningMethodRS256, nil
	}
	if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return k, ecMethod(k), nil
	}
	return nil, nil, errors.New("JWT_SIGNING_KEY: unsupported or malformed private key (want PKCS8/PKCS1/EC PEM)")
}

func ecMethod(k *ecdsa.PrivateKey) jwt.SigningMethod {
	switch k.Curve {
	case elliptic.P384():
		return jwt.SigningMethodES384
	case elliptic.P521():
		return jwt.SigningMethodES512
	default:
		return jwt.SigningMethodES256
	}
}

// Sign issues a short-lived token bound to a target service (aud).
func (s *Signer) Sign(sub, aud, roles, requestID string) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(s.ttl)
	claims := Claims{
		Roles:     roles,
		RequestID: requestID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			Audience:  jwt.ClaimStrings{aud},
			Issuer:    s.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	tok := jwt.NewWithClaims(s.method, claims)
	tok.Header["kid"] = s.kid
	signed, err := tok.SignedString(s.priv)
	return signed, exp, err
}

// KID returns the active key id.
func (s *Signer) KID() string { return s.kid }

// JWKS returns the public key set (JSON-serializable).
func (s *Signer) JWKS() JWKS {
	return JWKS{Keys: []JWK{s.publicJWK()}}
}

// JWKS is a JSON Web Key Set.
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// JWK is a single public key entry.
type JWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	// RSA
	N string `json:"n,omitempty"`
	E string `json:"e,omitempty"`
	// EC
	Crv string `json:"crv,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
}

func (s *Signer) publicJWK() JWK {
	b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
	switch pub := s.priv.Public().(type) {
	case *rsa.PublicKey:
		return JWK{
			Kty: "RSA", Use: "sig", Kid: s.kid, Alg: s.method.Alg(),
			N: b64(pub.N.Bytes()),
			E: b64(big.NewInt(int64(pub.E)).Bytes()),
		}
	case *ecdsa.PublicKey:
		byteLen := (pub.Curve.Params().BitSize + 7) / 8
		return JWK{
			Kty: "EC", Use: "sig", Kid: s.kid, Alg: s.method.Alg(),
			Crv: pub.Curve.Params().Name,
			X:   b64(leftPad(pub.X.Bytes(), byteLen)),
			Y:   b64(leftPad(pub.Y.Bytes(), byteLen)),
		}
	}
	return JWK{Kid: s.kid}
}

func leftPad(b []byte, size int) []byte {
	if len(b) >= size {
		return b
	}
	out := make([]byte, size)
	copy(out[size-len(b):], b)
	return out
}

// deriveKID produces a stable key id from the public key (SHA-256 thumbprint prefix).
func deriveKID(pub crypto.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(der)
	return base64.RawURLEncoding.EncodeToString(sum[:12]), nil
}
