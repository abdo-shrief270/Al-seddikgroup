#!/usr/bin/env bash
# Starts the site's image and asks it what a visitor and the server ask. site.sh <image>. Never on a server.
set -euo pipefail
id="$(docker run -d -p 127.0.0.1:18080:80 -e VERSION=v0.0.0 -e SITE_HOST=site.example.test "${1:?image}")"
trap 'docker logs --tail 20 "$id"; docker rm -f "$id" > /dev/null' EXIT
get() { curl -sS -m 5 --retry 10 --retry-delay 1 --retry-all-errors -H "Host: $1" "http://127.0.0.1:18080$2" "${@:3}"; }
is() { [ "$2" = "$3" ] || { echo "$1: expected $2, found $3"; exit 1; }; echo "ok: $1"; }
code() { get "$1" "$2" -o /dev/null -w '%{http_code}'; }
is "it names its version" '{"version":"v0.0.0","database":true,"cache":null}' "$(get anything.test /ready)"
is "the page is the repository's page" "$(sha256sum < apps/site/index.html)" "$(get site.example.test / | sha256sum)"
is "another address is sent to the site" "301 https://site.example.test/x?y=1" "$(get www.example.test '/x?y=1' -o /dev/null -w '%{http_code} %{redirect_url}')"
is "a page that is not there" 404 "$(code site.example.test /nothing)"
for path in /.git/config /infra/deploy/compose.yaml /script.js /.idea/workspace.xml /apps/site/index.html; do is "not served: $path" 404 "$(code site.example.test "$path")"; done
# Every file that the page and its styles name must be in the image.
files="$( { grep -oE '(images|fonts)/[A-Za-z0-9_./-]+\.[a-z0-9]+' apps/site/index.html apps/site/style.min.css -h; echo style.min.css; echo script.min.js; echo robots.txt; echo sitemap.xml; } | sort -u)"
for f in $files; do is "$f" 200 "$(code site.example.test "/$f")"; done
