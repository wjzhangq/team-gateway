#!/usr/bin/env bash
# Build a custom Caddy binary (route A: package third-party modules only).
#
# Per design D9: stock Caddy lacks DNS provider modules, and the domain-mode
# wildcard-certificate branch (`tls { dns <provider> ... }`) needs one compiled
# in. This script bakes the configured provider(s) into a custom caddy binary.
# It does NOT change the auth architecture — /team/authz stays an HTTP endpoint
# reached via forward_auth (route B, out of scope).
#
# DNS_PROVIDER may be:
#   empty            -> no DNS module; on-demand TLS only (stock caddy would also do)
#   "cloudflare"     -> --with github.com/caddy-dns/cloudflare
#   "cloudflare,alidns" -> multiple providers, comma-separated
#
# Extra modules can be appended via CADDY_EXTRA_MODULES (comma-separated import paths).
set -euo pipefail

CADDY_VERSION="${CADDY_VERSION:-v2.8.4}"
DNS_PROVIDER="${DNS_PROVIDER:-}"
CADDY_EXTRA_MODULES="${CADDY_EXTRA_MODULES:-}"
OUTPUT="${OUTPUT:-./bin/caddy}"

args=(build "$CADDY_VERSION" --output "$OUTPUT")

# Map provider short names -> caddy-dns module import paths.
if [[ -n "$DNS_PROVIDER" ]]; then
  IFS=',' read -ra providers <<< "$DNS_PROVIDER"
  for p in "${providers[@]}"; do
    p="$(echo "$p" | xargs)" # trim
    [[ -z "$p" ]] && continue
    args+=(--with "github.com/caddy-dns/${p}")
  done
fi

if [[ -n "$CADDY_EXTRA_MODULES" ]]; then
  IFS=',' read -ra mods <<< "$CADDY_EXTRA_MODULES"
  for m in "${mods[@]}"; do
    m="$(echo "$m" | xargs)"
    [[ -z "$m" ]] && continue
    args+=(--with "$m")
  done
fi

echo "xcaddy ${args[*]}"
xcaddy "${args[@]}"

echo "Built custom caddy -> $OUTPUT"
if [[ -z "$DNS_PROVIDER" ]]; then
  echo "NOTE: no DNS provider baked in. Wildcard certs unavailable; use on-demand TLS + /team/tls-check."
fi
