# Build a custom Caddy with DNS provider(s) baked in (design D9, route A).
# Build arg DNS_PROVIDER mirrors the runtime env: comma-separated caddy-dns names.
FROM caddy:2.8.4-builder AS builder

ARG DNS_PROVIDER=""
ARG CADDY_EXTRA_MODULES=""

# Assemble --with flags from the provider list. Empty => stock caddy (on-demand TLS only).
RUN set -eux; \
    args=""; \
    if [ -n "$DNS_PROVIDER" ]; then \
      for p in $(echo "$DNS_PROVIDER" | tr ',' ' '); do \
        args="$args --with github.com/caddy-dns/$p"; \
      done; \
    fi; \
    if [ -n "$CADDY_EXTRA_MODULES" ]; then \
      for m in $(echo "$CADDY_EXTRA_MODULES" | tr ',' ' '); do \
        args="$args --with $m"; \
      done; \
    fi; \
    xcaddy build $args --output /usr/bin/caddy

FROM caddy:2.8.4
COPY --from=builder /usr/bin/caddy /usr/bin/caddy
