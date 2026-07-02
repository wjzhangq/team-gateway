// Package caddy renders the entire Caddy config from the registry and pushes
// it to the Admin API. There is exactly one render path (decision D1): full,
// declarative, idempotent — never a single-item patch, never autosave as truth.
package caddy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"team-gateway/internal/config"
	"team-gateway/internal/store"
)

// Renderer builds Caddyfile text and loads it via the Admin API.
type Renderer struct {
	db    *store.DB
	gw    config.Gateway
	admin string
	http  *http.Client
}

// NewRenderer constructs a Renderer.
func NewRenderer(db *store.DB, gw config.Gateway) *Renderer {
	return &Renderer{
		db:    db,
		gw:    gw,
		admin: gw.CaddyAdmin,
		http:  &http.Client{Timeout: 10 * time.Second},
	}
}

// Reconcile renders the full config from all active services and POSTs it to
// the Admin API's /load. Called on startup and on every registry change.
func (r *Renderer) Reconcile(ctx context.Context) error {
	services, err := r.db.ListActiveServices(ctx)
	if err != nil {
		return fmt.Errorf("list active services: %w", err)
	}
	cfg := r.Render(services)
	return r.load(ctx, cfg)
}

// Render produces the full Caddyfile text. Ordering matters: the reserved
// /team/* segment is written before any service segment, 404 catch-all last
// (spec caddy-config-sync). Reserved segments never get forward_auth.
func (r *Renderer) Render(services []store.Service) string {
	prefix := r.gw.ReservedPrefix
	var b strings.Builder

	// Global options.
	fmt.Fprintf(&b, "{\n\tadmin %s\n", r.admin)
	if r.gw.DNSProvider == "" {
		// on-demand TLS needs the ask gate wired to tls-check.
		fmt.Fprintf(&b, "\ton_demand_tls {\n\t\task http://control-plane:8000/%s/tls-check\n\t}\n", prefix)
	}
	b.WriteString("}\n\n")

	// Split by mode.
	var pathSvcs, domainSvcs []store.Service
	for _, s := range services {
		switch s.Mode {
		case store.ModePath:
			pathSvcs = append(pathSvcs, s)
		case store.ModeDomain:
			domainSvcs = append(domainSvcs, s)
		}
	}

	// Path-mode site (portal domain = base domain).
	fmt.Fprintf(&b, "%s {\n", r.gw.BaseDomain)
	// 1) reserved platform segment first — NEVER forward_auth.
	fmt.Fprintf(&b, "\thandle /%s/* {\n\t\treverse_proxy control-plane:8000\n\t}\n\n", prefix)
	// 2) registered path services, one segment each.
	for _, s := range pathSvcs {
		b.WriteString(renderPathSegment(s, prefix))
	}
	// 3) catch-all 404.
	b.WriteString("\thandle {\n\t\trespond 404\n\t}\n}\n")

	// Domain-mode sites.
	if len(domainSvcs) > 0 {
		b.WriteString("\n")
		b.WriteString(r.renderDomainSites(domainSvcs, prefix))
	}

	return b.String()
}

// renderPathSegment renders one directory-mode service. forward_auth runs
// before the inner handle_path so /team/authz sees the ORIGINAL path; then
// handle_path strips the prefix and sets X-Forwarded-Prefix (spec).
func renderPathSegment(s store.Service, prefix string) string {
	slug := s.MatchKey
	var b strings.Builder
	fmt.Fprintf(&b, "\thandle /%s/* {\n", slug)
	fmt.Fprintf(&b, "\t\tforward_auth control-plane:8000 {\n")
	fmt.Fprintf(&b, "\t\t\turi /%s/authz\n", prefix)
	b.WriteString("\t\t\tcopy_headers Authorization X-Svc-Roles X-Auth-User X-Auth-Admin X-Request-Id\n")
	b.WriteString("\t\t}\n")
	fmt.Fprintf(&b, "\t\thandle_path /%s/* {\n", slug)
	fmt.Fprintf(&b, "\t\t\treverse_proxy %s {\n", s.UpstreamURL)
	fmt.Fprintf(&b, "\t\t\t\theader_up X-Forwarded-Prefix /%s\n", slug)
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n\n")
	return b.String()
}

// renderDomainSites renders domain-mode services. With a DNS provider we use a
// single wildcard site with per-service host matchers; without one we emit a
// per-subdomain on_demand site (spec caddy-config-sync).
func (r *Renderer) renderDomainSites(services []store.Service, prefix string) string {
	var b strings.Builder
	if r.gw.DNSProvider != "" {
		fmt.Fprintf(&b, "*.%s {\n", r.gw.BaseDomain)
		fmt.Fprintf(&b, "\ttls {\n\t\tdns %s {env.DNS_API_TOKEN}\n\t}\n", r.gw.DNSProvider)
		b.WriteString(forwardAuthBlock(prefix))
		for _, s := range services {
			host := s.MatchKey
			fmt.Fprintf(&b, "\t@%s host %s\n", safeMatcher(host), host)
			fmt.Fprintf(&b, "\treverse_proxy @%s %s\n", safeMatcher(host), s.UpstreamURL)
		}
		b.WriteString("\thandle {\n\t\trespond 404\n\t}\n}\n")
		return b.String()
	}
	// on-demand: one site per subdomain.
	for _, s := range services {
		fmt.Fprintf(&b, "%s {\n", s.MatchKey)
		b.WriteString("\ttls {\n\t\ton_demand\n\t}\n")
		b.WriteString(forwardAuthBlock(prefix))
		fmt.Fprintf(&b, "\treverse_proxy %s\n", s.UpstreamURL)
		b.WriteString("}\n\n")
	}
	return b.String()
}

func forwardAuthBlock(prefix string) string {
	var b strings.Builder
	b.WriteString("\tforward_auth control-plane:8000 {\n")
	fmt.Fprintf(&b, "\t\turi /%s/authz\n", prefix)
	b.WriteString("\t\tcopy_headers Authorization X-Svc-Roles X-Auth-User X-Auth-Admin X-Request-Id\n")
	b.WriteString("\t}\n")
	return b.String()
}

// safeMatcher makes a subdomain safe as a Caddy matcher label.
func safeMatcher(host string) string {
	return strings.NewReplacer(".", "_", "-", "_").Replace(host)
}

// load POSTs the rendered Caddyfile to the Admin API for zero-downtime reload.
func (r *Renderer) load(ctx context.Context, caddyfile string) error {
	url := "http://" + r.admin + "/load"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte(caddyfile)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/caddyfile")
	resp, err := r.http.Do(req)
	if err != nil {
		return fmt.Errorf("POST /load: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("caddy /load returned %d: %s", resp.StatusCode, string(body))
	}
	return nil
}
