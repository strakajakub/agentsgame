# Agentní hra na večírek

Mobilní webová aplikace (PWA) pro celovečerní agentní hru: frakce, tajné role, mise, příběh v aktech a ekonomika s dukáty. Engine je obecný a konkrétní hru (frakce, krycí jména, akty, hlášení, mise, hráči) nahrává Řídicí jako JSON konfiguraci, viz [docs/KONFIGURACE.md](docs/KONFIGURACE.md).

Aplikace umí dvě hry: **Frakce** (původní, popsaná níže) a **Zrádci** (dvě tajné strany, soudy a noční vraždy), viz [docs/ZRADCI.md](docs/ZRADCI.md) – pravidla, seznam věcí k tisku, postup organizátora a nasazení.

- **Frontend:** SvelteKit (Svelte 5) jako SPA, `web/`
- **Backend:** Go, SQLite (modernc, bez CGO), WebSocket, Web Push, `server/`
- Frontend se při buildu zapíše do `server/static` a Go ho vloží do binárky → nasazuje se **jeden soubor + jeden soubor databáze**.

## Vývoj

```bash
# backend (port 8080)
cd server
ADMIN_PASSWORD=tajne go run .

# frontend s hot reloadem (port 5173, /api a /ws proxy na 8080)
cd web
npm install
npm run dev
```

Řídicí: `http://localhost:5173/admin` (heslo z `ADMIN_PASSWORD`).

## Produkční build

```bash
cd web && npm ci && npm run build      # zapíše do ../server/static
cd ../server && go build -o agentgame .
ADMIN_PASSWORD=... PUBLIC_URL=https://hra.example.com DB_PATH=/var/lib/agentgame/agentgame.db ./agentgame
```

Nebo `docker build -t agent-game .` (viz `Dockerfile`).

### Proměnné prostředí

| Proměnná | Výchozí | Popis |
| --- | --- | --- |
| `ADDR` | `:8080` | Adresa serveru |
| `DB_PATH` | `agentgame.db` | Soubor SQLite |
| `ADMIN_PASSWORD` | `admin` (jen vývoj) | Heslo Řídicího |
| `PUBLIC_URL` | `http://localhost:8080` | Veřejná adresa (WebSocket origin, VAPID subscriber) |

**HTTPS je v produkci nutné** – bez něj nefunguje kamera, service worker ani push notifikace. Server dejte za reverzní proxy (Caddy / nginx) s certifikátem; proxy musí propouštět WebSocket na `/ws` a posílat `X-Forwarded-Proto`.

Zálohování: databáze je jeden soubor. Za běhu zálohujte přes `sqlite3 agentgame.db ".backup zaloha.db"`.

## Stránky

| Cesta | Kdo | Co |
| --- | --- | --- |
| `/join/<token>` | hráč | přihlášení z QR v obálce |
| `/app` | hráč | složka, nasazení (výběr frakce a rolí), Veřejná, frakce, peníze |
| `/admin` | Řídicí | eventy, hráči, fáze, moderace, peníze, paralýza, hlášení Ústředí |
| `/admin/<id>/print` | Řídicí | tisk kartiček s QR do obálek |
| `/screen/<id>` | projektor | Veřejná živě, hlasování, majetek frakcí |
| `/public/<id>` | kdokoli | čtení Veřejné, anonymní příspěvek ke schválení |
| `/admin/<id>/story` | Řídicí | akty, plánovaná hlášení, mise, fronta ke schválení, triggery |
| `/admin/<id>/dashboard` | Řídicí | ekonomika a průběh hry živě |
| `/admin/<id>/missions` | Řídicí | tisk karet misí s QR (fragmenty, trezor, mrtvá schránka) |

- **[docs/PRAVIDLA.md](docs/PRAVIDLA.md)**: pravidla enginu (mise, triggery, role, ekonomika, dashboard).
- **[docs/KONFIGURACE.md](docs/KONFIGURACE.md)**: formát konfigurace hry, ukázka v [docs/example-game.json](docs/example-game.json).
- Vlastní hry patří do složky `games/` (mimo git).

## Co umí

- Event a hráči, generování krycích jmen, agentních kódů a přihlašovacích QR.
- Výběr frakcí a rolí: hráči vidí jen počty, každý volí frakci + 2 role, hlasování o zápisu (2/3 hlasů a min. počet v každé frakci, nebo uzávěrka / Řídicí). Jeden šéf na frakci (los), šéf ≠ dvojitý agent.
- Kdo co ví: agent vidí agenty své frakce a šéfa, šéf i schopnosti, dvojitý agent obě frakce; nastrčení dvojitého agenta šéfem s krycí rolí.
- Veřejná: podpisy anonym / krycí jméno / frakce / šéf (ověřený), zpoždění odeslání řízené serverem, příspěvky nehráčů se schvalují.
- Frakční šifrovaný kanál, pokladny (stejné pro všechny frakce), peněženky, výplaty šéfa, anonymní převody, historie.
- Všechny role: vrah (nálepky s QR), svůdce, hacker, analytik, medik, bodyguard, kontrarozvědka, padělatel, drbna, spáč; identitní QR průkazy a skener.
- Konfigurace hry v JSON (nahrání při založení eventu i později, export zpět).
- Příběh v aktech: plánovaná hlášení Ústředí, mise (kódové, ruční se schválením, krtek), fragmenty seznamu, automatické triggery, prémie na konci.
- Dashboard Ústředí: peníze v oběhu, přítoky/odtoky, majetek frakcí v čase, aktivita schopností.
- Plátno, Web Push notifikace, čeština a angličtina.

## Testy

```bash
cd server && go test ./...
```

## Další kroky

Artefakty a černý trh, šeky a směnárna, dossiery.
