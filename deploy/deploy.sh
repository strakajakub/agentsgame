#!/usr/bin/env bash
# Nasazení hry Zrádci na https://zradci.ikki.cz. Spouští se z kořene repozitáře:
#   bash deploy/deploy.sh
# Obraz se sestaví lokálně (Docker) a na server jde jedním SSH přihlášením
# (každé přihlášení na server pípne kolegovi na Telegram, proto jen jedno).
set -euo pipefail

HOST="${ZRADCI_HOST:-root@46.36.35.221}"
KEY="${ZRADCI_KEY:-$HOME/.ssh/id_rsa}"
TAG="$(git rev-parse --short HEAD)"
if [ -n "$(git status --porcelain)" ]; then TAG="$TAG-dirty"; fi
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "== Sestavuji obraz zradci/app:$TAG"
docker build -q -t "zradci/app:$TAG" .
docker save -o "$WORK/image.tar" "zradci/app:$TAG"
cp deploy/docker-compose.yml deploy/server-install.sh "$WORK/"
cp -r deploy/nginx "$WORK/nginx"

echo "== Nahrávám na $HOST a instaluji"
tar -C "$WORK" -czf - . | ssh -i "$KEY" -o IdentitiesOnly=yes -o BatchMode=yes "$HOST" \
  "set -e; D=\$(mktemp -d /tmp/zradci-deploy.XXXXXX); tar -xzf - -C \"\$D\"; bash \"\$D/server-install.sh\" '$TAG'"
