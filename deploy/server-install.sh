#!/usr/bin/env bash
# Běží NA SERVERU jako root, spouští ho deploy/deploy.sh z rozbaleného balíčku.
# Jen přidává: vlastní adresáře, jeden kontejner, jeden vhost a jeden certifikát.
# Cizích webů se nedotýká; nginx se jen testuje a reloaduje, nikdy nerestartuje.
set -euo pipefail

DOMAIN=zradci.ikki.cz
APP=/srv/zradci
DATA=/srv/zradci-data
BACKUPS=/srv/zradci-backups
PORT=8094
TAG="${1:?image tag}"
HERE="$(cd "$(dirname "$0")" && pwd)"
AVAIL=/etc/nginx/sites-available/$DOMAIN.conf
ENABLED=/etc/nginx/sites-enabled/$DOMAIN.conf

say() { printf '\n== %s\n' "$*"; }

# Balíček (obraz má desítky MB) po sobě uklidíme vždy, i když skript skončí chybou,
# a s ním i zbytky po dřívějším nedokončeném nasazení.
trap 'rm -rf "$HERE"' EXIT
find /tmp -maxdepth 1 -type d -name 'zradci-deploy.*' ! -path "$HERE" -user root -exec rm -rf {} + 2>/dev/null || true

say "Kontrola portu $PORT"
if ss -ltn "sport = :$PORT" | grep -q LISTEN; then
  if ! docker ps --format '{{.Names}} {{.Ports}}' | grep -q "^zradci-app-1 .*:$PORT->"; then
    echo "Port $PORT už používá něco jiného. Končím, nic jsem nezměnil." >&2
    exit 1
  fi
fi

say "Nahrání obrazu zradci/app:$TAG"
docker load -i "$HERE/image.tar" | tail -1

say "Adresáře a nastavení"
install -d -m 0755 "$APP"
install -d -m 0750 -o 1000 -g 1000 "$DATA"
install -m 0644 "$HERE/docker-compose.yml" "$APP/docker-compose.yml"
if [ ! -f "$APP/.env" ]; then
  PASS="$(openssl rand -base64 18 | tr -d '/+=' | cut -c1-20)"
  ( umask 077; printf 'ADMIN_PASSWORD=%s\nPUBLIC_URL=https://%s\n' "$PASS" "$DOMAIN" > "$APP/.env" )
  echo "NOVÉ HESLO ORGANIZÁTORA: $PASS   (uloženo jen v $APP/.env)"
fi
sed -i '/^IMAGE_TAG=/d;/^HOST_PORT=/d;/^DATA_DIR=/d' "$APP/.env"
printf 'IMAGE_TAG=%s\nHOST_PORT=%s\nDATA_DIR=%s\n' "$TAG" "$PORT" "$DATA" >> "$APP/.env"

say "Záloha databáze před výměnou verze"
# Zálohy leží mimo adresář, do kterého zapisuje kontejner, a patří rootovi: root tak
# nikdy nepíše na cestu, kterou by aplikace mohla podvrhnout (symlink).
if [ -e "$DATA/agentgame.db" ]; then
  if [ -L "$DATA/agentgame.db" ] || [ ! -f "$DATA/agentgame.db" ]; then
    echo "$DATA/agentgame.db není obyčejný soubor. Končím." >&2
    exit 1
  fi
  install -d -m 0700 -o root -g root "$BACKUPS"
  cp --no-dereference --preserve=mode,timestamps "$DATA/agentgame.db" "$BACKUPS/agentgame-$(date +%Y%m%dT%H%M%S).db"
  find "$BACKUPS" -maxdepth 1 -type f -name 'agentgame-*.db' -printf '%T@ %p\n' | sort -rn | tail -n +6 | cut -d' ' -f2- | xargs -r rm -f --
fi

say "Start kontejneru"
( cd "$APP" && docker compose -p zradci up -d )
for i in $(seq 1 20); do
  if curl -fsS -o /dev/null "http://127.0.0.1:$PORT/" 2>/dev/null; then break; fi
  sleep 1
  if [ "$i" = 20 ]; then echo "Aplikace na portu $PORT neodpovídá." >&2; docker logs --tail 30 zradci-app-1 >&2; exit 1; fi
done
echo "aplikace odpovídá na 127.0.0.1:$PORT"

# Vhost se přepne, jen když nginx -t projde; jinak se vrátí předchozí stav.
install_vhost() {
  local src="$1" backup=""
  if [ -f "$AVAIL" ]; then backup="$(mktemp)"; cp -a "$AVAIL" "$backup"; fi
  install -m 0644 "$src" "$AVAIL"
  ln -sfn "$AVAIL" "$ENABLED"
  local out
  if out="$(nginx -t 2>&1)"; then
    systemctl reload nginx
    [ -n "$backup" ] && rm -f "$backup"
    return 0
  fi
  printf '%s\n' "$out" >&2
  if [ -n "$backup" ]; then cp -a "$backup" "$AVAIL"; rm -f "$backup"; else rm -f "$ENABLED" "$AVAIL"; fi
  echo "nginx -t neprošel, vhost jsem vrátil do původního stavu. Ostatní weby běží beze změny." >&2
  return 1
}

if [ ! -f "/etc/letsencrypt/live/$DOMAIN/fullchain.pem" ]; then
  say "Certifikát: dočasný HTTP vhost a certbot (webroot)"
  install_vhost "$HERE/nginx/$DOMAIN.http.conf"
  certbot certonly --webroot -w /var/www/certbot -d "$DOMAIN" --non-interactive --agree-tos --keep-until-expiring
fi

say "Vhost s HTTPS"
install_vhost "$HERE/nginx/$DOMAIN.conf"

say "Kontrola zvenku"
# Reload nginxu je asynchronní: nový vhost se chvíli po něm ještě nemusí hlásit.
for i in $(seq 1 10); do
  if curl -fsS -o /dev/null -w 'https://'"$DOMAIN"'/ -> %{http_code}\n' --resolve "$DOMAIN:443:127.0.0.1" "https://$DOMAIN/" 2>/dev/null; then break; fi
  sleep 1
  if [ "$i" = 10 ]; then echo "https://$DOMAIN/ zevnitř serveru neodpovídá, zkontrolujte ručně." >&2; exit 1; fi
done

say "Úklid starých obrazů"
docker images --format '{{.Repository}}:{{.Tag}}' | grep '^zradci/app:' | grep -v ":$TAG$" | xargs -r docker rmi >/dev/null 2>&1 || true
echo "Hotovo: https://$DOMAIN/admin"
