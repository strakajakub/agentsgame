# Zrádci – nový herní režim (návrh)

Stav: schváleno s úpravami 2026-12-16. Datum: 2026-12-16.

## Záměr

Večírková hra na 2,5–3 hodiny podle pořadu Zrádci. Hráči jsou tajně rozděleni na **zrádce** a **věrné**. Všechny akce se dějí ve fyzickém světě, mobil (webová stránka, přihlášení QR ze jmenovky) slouží jen ke komunikaci, hlasování a potvrzování skenem.

Jádro hry: komunikuje se pod **agentními jmény**, popravuje se **hráč**. Věrní skládají dvě informace: *který agent je zrádce* (orákulum) a *který hráč je ten agent* (odměna za úkol Řetěz).

## Cíle, ne-cíle

- Cíl: hratelné bez vysvětlování delšího než 5 minut, Řídicí hru jen posouvá tlačítkem.
- Vyřazený hráč jen přihlíží (rozhodnutí uživatele); hra proto vyřazuje nejvýš 9 lidí a trvá do 3 hodin.
- Ne-cíl: dukáty, frakce, pokladny, mise z Operace Jmelí, role mimo vraha/svůdce/medika.
- Anti-cíl: cokoli, čím jde v aplikaci *dokázat* vlastní stranu nebo identitu (žádný průkaz; ukazování displeje je pravidly zakázané).
- Operace Jmelí zůstává funkční jako původní režim.

## Přístupy

1. **Režim eventu ve stejné aplikaci (zvoleno).** Event dostane `mode` (`factions` | `traitors`). Sdílí se přihlášení, hráči, agentní jména, Veřejná, WebSocket, push, admin, tisk, nálepky vraha, svádění. Nové věci jdou do `server/traitors.go` a vlastních stránek. Nejméně práce, jedna binárka.
2. Kopie repozitáře / větev jen pro Zrádce. Jednodušší mazání starého kódu, ale dvojí údržba a uživatel chtěl „mód hry".
3. Zrádci jako konfigurace stávajících frakcí (2 frakce). Nejde: strana se losuje tajně, hlasování a vyřazování v enginu není.

## Pravidla

### Strany a role
- Zrádce losuje aplikace při startu hry: do 17 hráčů 3, 18–23 hráčů 3, od 24 hráčů 4 (Řídicí může počet přepsat).
- Zrádci se navzájem vidí (hráč i agentní jméno) a mají soukromý board.
- Schopnosti losuje aplikace nezávisle na straně, zhruba jedna na 6 hráčů od každé:
  - **Vrah:** 2 nálepky s QR. Kdo ji na sobě najde a naskenuje, je 20 min paralyzovaný: nehlasuje a nepíše. Nezabíjí.
  - **Svůdce:** po přípitku/dotyku a oboustranném potvrzení zjistí agentní jméno oběti (ne stranu).
  - **Medik:** osobně vyléčí paralýzu; jednou za hru může do konce noci označit hráče, kterého zrádci tu noc nezabijí.

### Komunikace (vždy pod agentním jménem)
- Veřejný board (stávající Veřejná, jen podpis agentním jménem nebo anonym).
- Soukromé zprávy agent ↔ agent.
- Board zrádců.
- Vyřazení a paralyzovaní jen čtou.

### Kolo (≈35 min, 5 kol)
Fáze spouští Řídicí tlačítkem, na projektoru běží odpočet.

1. **Úkol** (15 min) – viz níže.
2. **Odměna** – hlasování živých o agentním jménu (podle úkolu).
3. **Orákulum** (ve 2. a 4. kole; „jednou za čas", počet kol je v konfiguraci) – živí hlasují o agentním jménu; Ústředí veřejně a pravdivě oznámí „agent X je věrný / zrádce".
4. **Soud** (debata 10 + hlasování 5 min) – každý živý hlasuje pro popravu **hráče** (skutečné jméno). Hlasy jsou veřejné až po uzávěrce. Remíza: nové hlasování jen mezi nimi, pak los. Popravený odhalí stranu a agentní jméno.
5. **Noc** (5 min, ne po 5. kole) – zrádci na svém boardu hlasují o **hráči**. Imunní agent nebo hráč chráněný medikem přežije (zrádci se dozví jen „nepovedlo se"). Zavražděný odhalí agentní jméno; byl vždy věrný. Po každé vraždě (i nepovedené) Ústředí zveřejní **stopu**: agentní jméno jednoho žijícího zrádce, které ještě nezaznělo (dokud nějaké zbývá).

Konec: po 5. soudu, nebo dřív, když jsou popraveni všichni zrádci (vyhrají věrní) nebo je zrádců ≥ věrných. Jinak vyhrávají zrádci.

### Úkoly
| Kolo | Úkol | Splnění | Odměna | Sabotáž |
|---|---|---|---|---|
| 1 | **Řetěz** | QR plakát; každý živý smí skenovat 1×; aspoň ⌈1/3 živých věrných⌉ skenů věrných bezprostředně po sobě | živí odhlasují agenta, Ústředí zveřejní jeho hráče **pravdivě** | sken zrádce řadu přeruší; nevznikne-li řada, zveřejní se **falešný hráč**, kterého vyberou zrádci (nestihnou-li, los mezi živými) |
| 2 | **Puzzle A + B** | dvě QR puzzle (A3, 24 dílků), složené se skenuje v limitu | A: pravdivá dvojice hráč–agent (hlasování); B: hlasovaný agent je imunní příští noc | zdržování, schovaný dílek |
| 3 | **Řetěz II** | jako kolo 1, plakát je ukrytý (stopa na boardu) | jako kolo 1 | jako kolo 1 |
| 4 | **Operace Přípitky** | každý živý si připije se 3 živými, oba potvrdí v mobilu; splněno při ≥ 80 % | orákulum navíc (hned po úkolu) | příležitost pro svůdce |
| 5 | – | jen finální soud | | |

Hlasování o odměně vypadá vždy stejně a proběhne i po neúspěchu Řetězu; výsledek úkolu vidí jen zrádci a Řídicí.

### Vyřazení
Popravení a zavraždění ve hře končí: dostanou **černou nálepku**, v aplikaci už jen čtou veřejný board a výsledky. Úkolů se neúčastní, nehlasují, nepíšou, dál se baví na večírku.

## Technické řešení (rozhodnutí stavitele)
- `events.mode`; v režimu `traitors` se přeskočí výběr frakcí, `lockSelection` nahradí `startTraitors` (los stran a schopností).
- `players.side` (`traitor`/`faithful`), `players.dead_at`, `players.death_kind`.
- Obecná tabulka `polls` (kind: reward_reveal, reward_immunity, oracle, trial, murder; target agent/hráč; okruh voličů; uzávěrka) + `poll_votes`. Jeden kód pro všech pět hlasování.
- `rounds` (číslo, fáze, časy, výsledek úkolu), `chain_scans`, `toasts`, `dm_messages`, `immunities`.
- Stav kola je automat řízený adminem (`next phase`), uzávěrky hlasování hlídá stávající 10s ticker.
- Frontend: hráčská stránka `/app` se větví podle režimu (karty: Kolo, Boardy, Zprávy, Akce); `/screen` ukáže fázi, odpočet, živé/mrtvé, hlášení; admin dostane ovládání kola.
- Odstraní se v režimu traitors: peníze, průkaz, frakční kanál, mise, dashboard ekonomiky.
- Testy: Go test odehraje celou hru přes API (los, řetěz úspěch/sabotáž, imunita, remíza, konec).

## Tisk
1. Jmenovky s přihlašovacím QR a jménem hráče (existuje).
2. Plakáty Řetěz I a II (A4, QR).
3. Puzzle A a B (A3, QR s mřížkou řezu 6×4, rub označený A/B).
4. Nálepky jedu (existuje) a černé nálepky pro vyřazené (koupit hotové, netiskne se).
5. Pravidla pro hráče (A5, jedna strana) + tahák pro Řídicího (scénář po minutách).

## Otevřené
- Datum a počet hráčů (ovlivní jen čísla výše).
