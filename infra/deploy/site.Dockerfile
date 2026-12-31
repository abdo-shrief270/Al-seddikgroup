FROM caddy:2.11.9-alpine
COPY infra/deploy/Caddyfile /etc/caddy/Caddyfile
# Only what a visitor needs: no sources, no editor settings.
COPY apps/site/index.html apps/site/thanks.html apps/site/robots.txt apps/site/sitemap.xml \
     apps/site/style.min.css apps/site/script.min.js /srv/site/
COPY apps/site/fonts /srv/site/fonts
COPY apps/site/images /srv/site/images
RUN VERSION=v0.0.0 SITE_HOST=example.com caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
