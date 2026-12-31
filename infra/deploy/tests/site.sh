#!/usr/bin/env bash
# Starts the site's two images and asks them what a visitor and the server ask. site.sh <site image> <booking image>. Never on a server.
set -euo pipefail
net="site-test-$$"; docker network create "$net" > /dev/null
id="$(docker run -d --network "$net" -p 127.0.0.1:18080:80 -e VERSION=v0.0.0 -e SITE_HOST=site.example.test "${1:?image}")"
form="$(docker run -d --network "$net" --network-alias booking --read-only --cap-drop ALL -e SITE_HOST=site.example.test -e MAIL_HOST=mail.invalid -e MAIL_PORT=465 -e MAIL_USER=a@example.test -e MAIL_TO=a@example.test -e MAIL_PASSWORD=not-a-password "${2:?image}")"
trap 'docker logs --tail 20 "$id"; docker logs --tail 20 "$form"; docker rm -f "$id" "$form" > /dev/null; docker network rm "$net" > /dev/null' EXIT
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
# The booking form, through the site. The mail server does not exist here, so a good request ends in 502, and the page says so.
for _ in $(seq 1 20); do docker exec "$form" /booking check && break; sleep 0.5; done
book() { # <visitor> <origin> [more fields]
  curl -sS -m 30 -o /dev/null -w '%{http_code}' -H 'Host: site.example.test' -H "X-Forwarded-For: $1" -H "Origin: $2" -F 'الاسم=عميل' -F 'رقم الهاتف=0100000000' -F 'المنطقة=القاهرة' -F 'الخدمة=مطابخ' -F 'تفاصيل المشروع=تجربة' "${@:3}" http://127.0.0.1:18080/booking
}
home=https://site.example.test
is "the page sends its form to the site itself" 1 "$(grep -c 'action="/booking"' apps/site/index.html)"
is "a robot is told that all went well" 200 "$(book 203.0.113.1 "$home" -F _honey=x)"
is "another page cannot use the form" 403 "$(book 203.0.113.1 https://other.example.test)"
is "a request that is not whole" 422 "$(book 203.0.113.1 "$home" -F 'email=not an address')"
is "opening the address is not a request" 405 "$(code site.example.test /booking)"
for n in 1 2 3 4 5; do is "an email that could not be sent is said ($n)" 502 "$(book 203.0.113.9 "$home")"; done
is "the sixth request of one visitor waits" 429 "$(book 203.0.113.9 "$home")"
is "another visitor does not" 502 "$(book 203.0.113.10 "$home")"
is "the log holds no visitor's data" 0 "$(docker logs "$form" 2>&1 | grep -cE '0100000000|عميل|203\.0\.113' || true)"
