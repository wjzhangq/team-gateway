// Package auth wires the control plane to Keycloak over OIDC and manages the
// server-side session (Redis) plus its cookie. Enterprise identity sources are
// federated inside Keycloak; the gateway only speaks OIDC (spec oidc-authentication).
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"team-gateway/internal/config"
	"team-gateway/internal/store"
)

// Authenticator handles the OIDC dance and session lifecycle.
type Authenticator struct {
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	oauth    oauth2.Config
	sessions *store.Sessions
	cfg      config.Gateway
	issuer   string
}

// New constructs an Authenticator, discovering the Keycloak OIDC provider.
func New(ctx context.Context, kc config.Keycloak, gw config.Gateway, sessions *store.Sessions) (*Authenticator, error) {
	provider, err := oidc.NewProvider(ctx, kc.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery (%s): %w", kc.Issuer, err)
	}
	return &Authenticator{
		provider: provider,
		verifier: provider.Verifier(&oidc.Config{ClientID: kc.ClientID}),
		oauth: oauth2.Config{
			ClientID:     kc.ClientID,
			ClientSecret: kc.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  kc.RedirectURI,
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
		},
		sessions: sessions,
		cfg:      gw,
		issuer:   kc.Issuer,
	}, nil
}

const stateCookie = "team_oidc_state"
const returnCookie = "team_oidc_return"

// StartLogin redirects the browser to Keycloak with a fresh state + return URL.
func (a *Authenticator) StartLogin(w http.ResponseWriter, r *http.Request, returnTo string) {
	state, err := randToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	a.setShortCookie(w, stateCookie, state)
	if returnTo != "" {
		a.setShortCookie(w, returnCookie, returnTo)
	}
	http.Redirect(w, r, a.oauth.AuthCodeURL(state), http.StatusFound)
}

// LoginResult carries the established session outcome.
type LoginResult struct {
	Session  *store.Session
	ReturnTo string
}

// ErrStateMismatch indicates a CSRF/replay guard failure on callback.
var ErrStateMismatch = errors.New("oidc state mismatch")

// Complete validates the callback, exchanges the code, and builds a session
// value (not yet persisted — caller decides, so login logging can wrap it).
func (a *Authenticator) Complete(ctx context.Context, r *http.Request) (*store.Session, string, error) {
	stateCk, err := r.Cookie(stateCookie)
	if err != nil || stateCk.Value == "" || stateCk.Value != r.URL.Query().Get("state") {
		return nil, "", ErrStateMismatch
	}
	oauth2Token, err := a.oauth.Exchange(ctx, r.URL.Query().Get("code"))
	if err != nil {
		return nil, "", fmt.Errorf("code exchange: %w", err)
	}
	rawID, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		return nil, "", errors.New("no id_token in token response")
	}
	idToken, err := a.verifier.Verify(ctx, rawID)
	if err != nil {
		return nil, "", fmt.Errorf("verify id_token: %w", err)
	}
	var claims struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
		Name  string `json:"name"`
		IDP   string `json:"identity_provider"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, "", fmt.Errorf("parse claims: %w", err)
	}
	returnTo := "/"
	if ck, err := r.Cookie(returnCookie); err == nil && ck.Value != "" {
		returnTo = ck.Value
	}
	sess := &store.Session{Sub: claims.Sub, Email: claims.Email, Name: claims.Name, IDP: claims.IDP}
	return sess, returnTo, nil
}

// Persist stores the session and sets the cookie.
func (a *Authenticator) Persist(ctx context.Context, w http.ResponseWriter, sess *store.Session) error {
	id, err := a.sessions.Create(ctx, sess)
	if err != nil {
		return err
	}
	a.setSessionCookie(w, id)
	a.clearCookie(w, stateCookie)
	a.clearCookie(w, returnCookie)
	return nil
}

// Logout invalidates the session and clears the cookie.
func (a *Authenticator) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(a.cfg.CookieName); err == nil && ck.Value != "" {
		_ = a.sessions.Delete(ctx, ck.Value)
	}
	a.clearCookie(w, a.cfg.CookieName)
}

// Session loads the current session from the request cookie.
// Returns store.ErrSessionStoreDown (→503) or store.ErrSessionNotFound (→login).
func (a *Authenticator) Session(ctx context.Context, r *http.Request) (*store.Session, error) {
	ck, err := r.Cookie(a.cfg.CookieName)
	if err != nil || ck.Value == "" {
		return nil, store.ErrSessionNotFound
	}
	return a.sessions.Get(ctx, ck.Value)
}

// LogoutURL builds the Keycloak RP-initiated logout URL if available.
func (a *Authenticator) LogoutURL(redirect string) string {
	var claims struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := a.provider.Claims(&claims); err != nil || claims.EndSession == "" {
		return redirect
	}
	return claims.EndSession + "?post_logout_redirect_uri=" + redirect
}

func (a *Authenticator) setSessionCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cfg.CookieName,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *Authenticator) setShortCookie(w http.ResponseWriter, name, val string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    val,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(10 * time.Minute),
	})
}

func (a *Authenticator) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func randToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
