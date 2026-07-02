package caddy

import (
	"strings"
	"testing"

	"team-gateway/internal/config"
	"team-gateway/internal/store"
)

func newTestRenderer(dnsProvider string) *Renderer {
	return &Renderer{
		gw: config.Gateway{
			BaseDomain:     "apps.example.com",
			ReservedPrefix: "team",
			CaddyAdmin:     "127.0.0.1:2019",
			DNSProvider:    dnsProvider,
		},
		admin: "127.0.0.1:2019",
	}
}

// TestRenderReservedSegmentFirst asserts the reserved /team/* handle precedes
// any service segment and the 404 catch-all is last (spec caddy-config-sync).
func TestRenderReservedSegmentFirst(t *testing.T) {
	r := newTestRenderer("")
	out := r.Render([]store.Service{
		{Mode: store.ModePath, MatchKey: "svc-a", UpstreamURL: "svc-a:8080", PermMode: store.PermModeRBAC},
	})

	reserved := strings.Index(out, "handle /team/*")
	svc := strings.Index(out, "handle /svc-a/*")
	catchall := strings.Index(out, "respond 404")

	if reserved < 0 || svc < 0 || catchall < 0 {
		t.Fatalf("missing expected segments in:\n%s", out)
	}
	if !(reserved < svc && svc < catchall) {
		t.Errorf("ordering wrong: reserved=%d svc=%d catchall=%d\n%s", reserved, svc, catchall, out)
	}
	// Reserved segment MUST NOT carry forward_auth.
	reservedBlock := out[reserved:svc]
	if strings.Contains(reservedBlock, "forward_auth") {
		t.Errorf("reserved segment must not have forward_auth:\n%s", reservedBlock)
	}
}

// TestRenderPathSegmentShape checks forward_auth precedes handle_path, the
// prefix is stripped, and X-Forwarded-Prefix is set (spec §5.2).
func TestRenderPathSegmentShape(t *testing.T) {
	out := renderPathSegment(store.Service{
		Mode: store.ModePath, MatchKey: "svc-a", UpstreamURL: "svc-a:8080",
	}, "team")

	fa := strings.Index(out, "forward_auth")
	hp := strings.Index(out, "handle_path /svc-a/*")
	if fa < 0 || hp < 0 {
		t.Fatalf("missing forward_auth or handle_path:\n%s", out)
	}
	if fa > hp {
		t.Errorf("forward_auth must come before handle_path:\n%s", out)
	}
	if !strings.Contains(out, "uri /team/authz") {
		t.Errorf("forward_auth should target /team/authz:\n%s", out)
	}
	if !strings.Contains(out, "header_up X-Forwarded-Prefix /svc-a") {
		t.Errorf("missing X-Forwarded-Prefix:\n%s", out)
	}
	if !strings.Contains(out, "copy_headers Authorization X-Svc-Roles X-Auth-User X-Auth-Admin X-Request-Id") {
		t.Errorf("copy_headers missing expected identity headers:\n%s", out)
	}
}

// TestRenderDomainWildcard: with a DNS provider, one wildcard site with per-host
// matchers (spec §5.3, wildcard branch).
func TestRenderDomainWildcard(t *testing.T) {
	r := newTestRenderer("cloudflare")
	out := r.Render([]store.Service{
		{Mode: store.ModeDomain, MatchKey: "svc-a.apps.example.com", UpstreamURL: "svc-a:8080"},
		{Mode: store.ModeDomain, MatchKey: "svc-b.apps.example.com", UpstreamURL: "svc-b:8080"},
	})
	if !strings.Contains(out, "*.apps.example.com {") {
		t.Errorf("expected wildcard site:\n%s", out)
	}
	if !strings.Contains(out, "dns cloudflare") {
		t.Errorf("expected dns cloudflare directive:\n%s", out)
	}
	if strings.Contains(out, "on_demand") {
		t.Errorf("wildcard mode should not emit on_demand:\n%s", out)
	}
	if !strings.Contains(out, "host svc-a.apps.example.com") || !strings.Contains(out, "host svc-b.apps.example.com") {
		t.Errorf("expected per-host matchers:\n%s", out)
	}
}

// TestRenderDomainOnDemand: without a DNS provider, per-subdomain on_demand
// sites and a global on_demand_tls ask gate (spec §5.3, on-demand branch).
func TestRenderDomainOnDemand(t *testing.T) {
	r := newTestRenderer("")
	out := r.Render([]store.Service{
		{Mode: store.ModeDomain, MatchKey: "svc-a.apps.example.com", UpstreamURL: "svc-a:8080"},
	})
	if !strings.Contains(out, "on_demand_tls {") {
		t.Errorf("expected global on_demand_tls ask gate:\n%s", out)
	}
	if !strings.Contains(out, "tls-check") {
		t.Errorf("on_demand ask should point at tls-check:\n%s", out)
	}
	if !strings.Contains(out, "svc-a.apps.example.com {") {
		t.Errorf("expected per-subdomain site:\n%s", out)
	}
	if !strings.Contains(out, "on_demand") {
		t.Errorf("expected on_demand inside site tls block:\n%s", out)
	}
	if strings.Contains(out, "dns cloudflare") {
		t.Errorf("on-demand mode should not emit a dns provider:\n%s", out)
	}
}

// TestRenderAdminBinding ensures the rendered global options carry the admin
// endpoint we configured (Admin API isolation, spec §Admin API 隔离).
func TestRenderAdminBinding(t *testing.T) {
	r := newTestRenderer("")
	out := r.Render(nil)
	if !strings.Contains(out, "admin 127.0.0.1:2019") {
		t.Errorf("expected admin binding in global options:\n%s", out)
	}
}
