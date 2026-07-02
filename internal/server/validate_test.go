package server

import (
	"net/http"
	"strings"
	"testing"

	"team-gateway/internal/config"
	"team-gateway/internal/store"
)

func requestWithForwardedURI(uri string) *http.Request {
	r, _ := http.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-Uri", uri)
	return r
}

// slugFormatValid mirrors the format/reserved-word gate in validateMatchKey,
// which runs BEFORE the DB uniqueness check. We test that pure portion here
// (the uniqueness leg needs a live DB and is covered by integration smoke).
func slugFormatValid(prefix, key string) bool {
	if key == prefix {
		return false
	}
	if _, bad := reservedWords[key]; bad {
		return false
	}
	return slugRe.MatchString(key)
}

func TestSlugRegex(t *testing.T) {
	valid := []string{"svc-a", "a1", "my-service-123", "ab"}
	invalid := []string{
		"Svc",       // uppercase
		"1svc",      // leading digit
		"svc_a",     // underscore
		"a",         // too short (min 2 chars: first + at least 1)
		"svc.a",     // dot
		"-svc",      // leading dash
		"",          // empty
		strings.Repeat("a", 40), // too long (>31)
	}
	for _, s := range valid {
		if !slugRe.MatchString(s) {
			t.Errorf("slug %q should be valid", s)
		}
	}
	for _, s := range invalid {
		if slugRe.MatchString(s) {
			t.Errorf("slug %q should be invalid", s)
		}
	}
}

func TestSlugReservedWords(t *testing.T) {
	const prefix = "team"
	// Reserved prefix and reserved words are rejected even if regex-valid.
	for _, s := range []string{"team", "api", "static", "admin"} {
		if slugFormatValid(prefix, s) {
			t.Errorf("slug %q should be rejected (reserved)", s)
		}
	}
	// A normal slug passes the format/reserved gate.
	if !slugFormatValid(prefix, "svc-a") {
		t.Error("svc-a should pass format/reserved gate")
	}
}

func TestSubdomainValidation(t *testing.T) {
	const base = "apps.example.com"
	cases := map[string]bool{
		"svc-a.apps.example.com":       true,
		"svc-b.apps.example.com":       true,
		"apps.example.com":             false, // the base itself is not a subdomain
		"svc.other.com":                false, // wrong base
		"apps.example.com.evil.com":    false, // suffix trick
		"a.b.apps.example.com":         true,  // deeper subdomain still under base
	}
	for host, want := range cases {
		if got := isSubdomainOf(host, base); got != want {
			t.Errorf("isSubdomainOf(%q, %q) = %v, want %v", host, base, got, want)
		}
	}
}

// TestValidateMatchKeyDomainRejectsOutside covers the domain-mode format leg of
// validateMatchKey (rejection happens before any DB call, so a nil-DB Server is
// safe here).
func TestValidateMatchKeyDomainRejectsOutside(t *testing.T) {
	s := &Server{cfg: &config.Config{Gateway: config.Gateway{
		BaseDomain: "apps.example.com", ReservedPrefix: "team",
	}}}
	err := s.validateMatchKey(nil, store.ModeDomain, "svc.other.com")
	if err == nil || !strings.Contains(err.Error(), "under") {
		t.Errorf("expected out-of-base rejection, got %v", err)
	}
}

// TestValidateMatchKeyPathFormat covers the path-mode format legs (all reject
// before the DB uniqueness check).
func TestValidateMatchKeyPathFormat(t *testing.T) {
	s := &Server{cfg: &config.Config{Gateway: config.Gateway{
		BaseDomain: "apps.example.com", ReservedPrefix: "team",
	}}}
	for _, tc := range []struct {
		key, wantSub string
	}{
		{"team", "reserved"},
		{"admin", "reserved word"},
		{"1bad", "must match"},
	} {
		err := s.validateMatchKey(nil, store.ModePath, tc.key)
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("key %q: expected error containing %q, got %v", tc.key, tc.wantSub, err)
		}
	}
}

func TestFirstPathSegment(t *testing.T) {
	cases := map[string]string{
		"/svc-a/foo/bar":     "svc-a",
		"/svc-a":             "svc-a",
		"/svc-a/":            "svc-a",
		"/svc-a?x=1":         "svc-a",
		"/svc-a/foo?x=1":     "svc-a",
		"":                   "",
		"/":                  "",
	}
	for uri, want := range cases {
		if got := firstPathSegment(uri); got != want {
			t.Errorf("firstPathSegment(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestOriginalQueryParam(t *testing.T) {
	r := requestWithForwardedURI("/svc-a/foo?resource_id=kb-42&x=1")
	if got := originalQueryParam(r, "resource_id"); got != "kb-42" {
		t.Errorf("resource_id = %q, want kb-42", got)
	}
	if got := originalQueryParam(r, "missing"); got != "" {
		t.Errorf("missing param = %q, want empty", got)
	}
}
