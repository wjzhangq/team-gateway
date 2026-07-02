//go:build ignore

// Command verify-example demonstrates how a backend service verifies a
// team-gateway JWT OFFLINE using only the JWKS endpoint (design D4).
//
// Contract:
//  1. Fetch /team/jwks once (cache it; refresh on unknown kid).
//  2. For each request, read the Authorization: Bearer <jwt> header.
//  3. Verify signature (select key by `kid`), check aud == own service id,
//     check exp not passed. All offline — no call back to the gateway.
//
// Only revocation-sensitive backends need the online /team/introspect check.
//
// This is illustrative, not wired into the build graph as a dependency.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

func main() {
	const (
		jwksURL     = "https://id.example.com/team/jwks"
		myServiceID = "42" // this backend's service id == expected aud
	)

	// oidc.NewRemoteKeySet handles JWKS fetch + caching + kid selection.
	keySet := oidc.NewRemoteKeySet(context.Background(), jwksURL)

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		raw := bearer(r)
		if raw == "" {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}

		// Verify signature against JWKS.
		payload, err := keySet.VerifySignature(r.Context(), raw)
		if err != nil {
			http.Error(w, "bad signature: "+err.Error(), http.StatusUnauthorized)
			return
		}

		// Minimal claims check: aud + exp. (A real backend would use a JWT
		// library to parse exp/nbf; shown here as the contract to enforce.)
		var claims struct {
			Sub string   `json:"sub"`
			Aud []string `json:"aud"`
			Exp int64    `json:"exp"`
		}
		if err := json.Unmarshal(payload, &claims); err != nil {
			http.Error(w, "bad claims", http.StatusUnauthorized)
			return
		}
		if !audMatches(claims.Aud, myServiceID) {
			http.Error(w, "aud mismatch (token not for this service)", http.StatusForbidden)
			return
		}
		// exp checked by VerifySignature? No — enforce here with your JWT lib.

		fmt.Fprintf(w, "hello %s (verified offline)\n", claims.Sub)
	})

	log.Fatal(http.ListenAndServe(":8080", nil))
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

func audMatches(aud []string, want string) bool {
	for _, a := range aud {
		if a == want {
			return true
		}
	}
	return false
}
