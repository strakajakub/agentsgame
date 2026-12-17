# Nasazení na zradci.ikki.cz

```bash
bash deploy/deploy.sh          # z kořene repozitáře, potřebuje lokální Docker
```

Co to udělá: sestaví obraz lokálně, jedním SSH přihlášením ho nahraje na server
(46.36.35.221, `root`, klíč `~/.ssh/id_rsa`) a spustí `server-install.sh`.

Na serveru vznikne jen tohle:

| Co | Kde |
| --- | --- |
| compose + `.env` (heslo organizátora) | `/srv/zradci` |
| databáze SQLite | `/srv/zradci-data` |
| zálohy databáze před každým nasazením (posledních 5, jen root) | `/srv/zradci-backups` |
| kontejner `zradci-app-1` | `127.0.0.1:8094`, strop 256 MB |
| vhost | `/etc/nginx/sites-available/zradci.ikki.cz.conf` |
| certifikát Let's Encrypt (webroot `/var/www/certbot`, obnovuje `certbot.timer`) | `zradci.ikki.cz` |

Server je sdílený s cizími weby. Skript proto nic cizího nemění, skončí, když je
port 8094 obsazený, a nový vhost zapne jen po úspěšném `nginx -t` (jinak ho
vrátí). nginx se jen reloaduje, nikdy nerestartuje.

Heslo organizátora se vygeneruje při prvním nasazení, vypíše se jednou a zůstane
v `/srv/zradci/.env`. Další nasazení ho nemění.

## Po akci: odstranění

```bash
cd /srv/zradci && docker compose -p zradci down
rm /etc/nginx/sites-enabled/zradci.ikki.cz.conf /etc/nginx/sites-available/zradci.ikki.cz.conf
nginx -t && systemctl reload nginx
certbot delete --cert-name zradci.ikki.cz
rm -rf /srv/zradci /srv/zradci-data /srv/zradci-backups   # smaže i databázi hry a zálohy
```
