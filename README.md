# Agentní hra na večírek

Mobilní webová aplikace (PWA) pro celovečerní hru ve skutečném světě. Hráči mají telefon, organizátor počítač, všechno ostatní se odehrává v místnosti.

Aplikace umí dvě hry:

- **Zrádci** (větev `zradci`, nasazeno): dvě tajné strany, soudy a noční vraždy. Popsáno hned níže, podrobně v [docs/ZRADCI.md](docs/ZRADCI.md).
- **Frakce** (původní hra „Operace Jmelí“, větev `main`): frakce, tajné role, mise, příběh v aktech a dukáty. Popsáno v části [Frakce](#frakce).

## Zrádci

### Kde to běží

| Co | Kde |
| --- | --- |
| Hra | https://zradci.ikki.cz |
| Organizátor | https://zradci.ikki.cz/admin (zadává se jen heslo) |
| Heslo organizátora | na serveru v `/srv/zradci/.env`, do repozitáře nepatří |
| Nasazení nové verze | `bash deploy/deploy.sh` z kořene repozitáře, viz [deploy/README.md](deploy/README.md) |

Server je sdílený s cizími weby. Nasazovací skript proto jen přidává vlastní věci, nginx pouze reloaduje a databázi před každou výměnou verze zálohuje.

### Pravidla ve zkratce

- **Dvě strany.** Zrádci (2 pro 10–11 hráčů, 3 pro 12–20) se navzájem znají. Věrní nevědí nic.
- **Dvě jména.** Každý má skutečné jméno a tajné agentní jméno. V aplikaci se píše jen pod agentním, u soudu se hlasuje pro skutečné.
- **Pět kol**, každé má fáze: úkol → odměna → (ve 2. a 4. kole orákulum) → soud → noc. Fáze přepíná organizátor tlačítkem „Další“.
- **Úkol Řetěz.** Plakát s QR musí těsně po sobě naskenovat třetina věrných. Věrný smí skenovat jednou za kolo, zrádce opakovaně vždy po 30 s a každým skenem řadu přeruší.
- **Odměna.** Hráči odhlasují agentní jméno a Ústředí řekne, kdo se za ním skrývá. Po povedeném Řetězu pravdivě, po zkaženém lež, kterou vyberou zrádci. Jestli se Řetěz povedl, vědí jen zrádci.
- **Orákulum** pravdivě řekne, jestli je zvolený agent zrádce.
- **Soud.** Debata nahlas, pak hlasování. Hlasovat lze i pro sebe. Při shodě rozstřel, pak los. Popravený odhalí agentní jméno i stranu.
- **Noc.** Zrádci v tajné poradě odhlasují oběť. Ráno může přijít stopa (agentní jméno jednoho zrádce); dva zrádci zůstanou vždy bez stopy.
- **Ukázání identity.** Hráč zobrazí jednorázový QR (platí 60 s), druhý ho naskenuje a uvidí jeho skutečné i agentní jméno, stranu ne. Nejvýš dvěma lidem za kolo. Koho vidělo dost ostatních a je věrný, toho Ústředí ráno veřejně prověří (jednoho za kolo). Kdo se ukáže zrádci, toho mohou zrádci zabít navíc k běžné oběti.
- **Zrádce se může vydávat za jiného agenta.** Nastaví si to v tajné poradě a platí to pro QR, podpis na veřejné zdi i soukromé zprávy.
- **Výhra.** Věrní, když popraví všechny zrádce. Zrádci, když jich je stejně jako věrných, nebo když po pátém soudu aspoň jeden žije.
- **Vyřazení.** Popravení a zavraždění už jen čtou. Koho vyřadí organizátor ručně, toho strana zůstane tajná.

Hra nemá žádné zvláštní schopnosti (vrah, medik a svůdce byli zrušeni).

### Co vidí hráč na telefonu

| Záložka | Co tam je |
| --- | --- |
| Hra | co se děje, hlasování, tajná karta a přehled „kdo je kdo“ (obojí jen při podržení tlačítka) |
| Veřejná | zeď pro všechny včetně hlášení Ústředí, stejná jako na plátně |
| Zprávy | soukromé zprávy mezi agenty; zrádci tu mají tajnou poradu |
| Akce | skener na plakát a cizí QR, ukázání vlastní identity |

### Postup organizátora

Podrobně včetně scénáře večera po minutách: [docs/ZRADCI.md](docs/ZRADCI.md).

**Předem**

1. V `/admin` založit hru (typ *Zrádci*).
2. Vytisknout plakát Řetěz (*Tisk: plakát Řetěz*). Je to jediný nutný tisk a kódy jsou pro každou hru jiné, takže tisknout až z ostré hry.
3. Koupit černé nálepky pro vyřazené.
4. Vyzkoušet jedno kolo na skutečných telefonech (iPhone i Android).

**Na místě**

1. Vložit jména hráčů, jedno na řádek.
2. Kliknutím na jméno označit přání: 🗡 zrádce, 🛡 věrný. Kdo je označený 🗡, stane se zrádcem; je-li jich víc než míst, rozhodne mezi nimi los, je-li jich míň, zbytek se dolosuje.
3. Otevřít *Přihlášení hráčů: QR na obrazovce*. Hráči chodí po jednom, každý naskenuje svůj kód, u jména se objeví ✓. Obrazovku nenatáčet do místnosti.
4. Vylepit plakát, zapnout plátno (`/screen/<id>`), promítnout pravidla.
5. Zkontrolovat počet zrádců a *Spustit hru*. Dál už jen tlačítko „Další“.

Prezentace pravidel pro hráče: https://claude.ai/artifact/M51WCmomr1HQhKr8ZswMuU (soukromá, vidí ji jen vlastník, dokud ji nenasdílí).

### Stránky hry Zrádci

| Cesta | Kdo | Co |
| --- | --- | --- |
| `/admin` | organizátor | přihlášení, seznam her, nová hra |
| `/admin/<id>/traitors` | organizátor | řídicí stránka: hráči, přání, start, „Další“, pravda o hře |
| `/admin/<id>/checkin` | organizátor | přihlašovací QR hráčů na obrazovce, po jednom |
| `/admin/<id>/tprint` | organizátor | tisk plakátu Řetěz |
| `/screen/<id>` | plátno | veřejná zeď, fáze, vyřazení, na konci vítěz |
| `/join/<token>` | hráč | přihlášení z QR |
| `/app/t` | hráč | hra na telefonu |

### Co je ověřené a co ne

- **Ověřeno automaticky:** pravidla (testy v Go), telefon hráče v Chromu s mobilním zobrazením včetně skenu plakátu podstrčenou kamerou, celý večer z pohledu organizátora v Playwrightu (`e2e/`), obojí proti Docker kontejneru.
- **Neověřeno:** skutečné telefony. Kamera v reálném světle, notifikace, iPhone se Safari a skenování QR z jednoho telefonu druhým. Vyzkoušejte před akcí.

## Technika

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

Nebo `docker build -t agent-game .` (viz `Dockerfile`). Nasazení na zradci.ikki.cz: [deploy/README.md](deploy/README.md).

### Proměnné prostředí

| Proměnná | Výchozí | Popis |
| --- | --- | --- |
| `ADDR` | `:8080` | Adresa serveru |
| `DB_PATH` | `agentgame.db` | Soubor SQLite |
| `ADMIN_PASSWORD` | `admin` (jen vývoj) | Heslo Řídicího |
| `PUBLIC_URL` | `http://localhost:8080` | Veřejná adresa (WebSocket origin, VAPID subscriber) |

**HTTPS je v produkci nutné** – bez něj nefunguje kamera, service worker ani push notifikace. Server dejte za reverzní proxy (Caddy / nginx) s certifikátem; proxy musí propouštět WebSocket na `/ws` a posílat `X-Forwarded-Proto`.

Zálohování: databáze je jeden soubor. Za běhu zálohujte přes `sqlite3 agentgame.db ".backup zaloha.db"`.

## Frakce

Engine je obecný a konkrétní hru (frakce, krycí jména, akty, hlášení, mise, hráči) nahrává Řídicí jako JSON konfiguraci, viz [docs/KONFIGURACE.md](docs/KONFIGURACE.md).

### Stránky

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

### Co umí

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
cd server && go test ./...        # pravidla a API
cd web && npx svelte-check          # typy ve frontendu
```

Test celého večera organizátora v prohlížeči (Playwright proti Docker kontejneru): [e2e/README.md](e2e/README.md).

## Další kroky (Frakce)

Artefakty a černý trh, šeky a směnárna, dossiery.
