FROM caddy:2.11.9-alpine
COPY infra/deploy/Caddyfile /etc/caddy/Caddyfile
# Only what a visitor needs: no sources, no editor settings.
COPY index.html thanks.html robots.txt sitemap.xml style.min.css script.min.js /srv/site/
COPY fonts /srv/site/fonts
COPY images /srv/site/images
RUN VERSION=v0.0.0 SITE_HOST=example.com caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
