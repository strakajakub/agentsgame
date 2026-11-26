# Konfigurace hry

Engine je obecný. Všechno, co patří ke konkrétní hře, je v jednom JSON souboru, který Řídicí nahraje v administraci:

- **při zakládání eventu** (`/admin` → *Nový event* → *Konfigurace hry*), nebo
- **do existujícího eventu** (*Příběh a mise* → *Nahrát konfiguraci*).

Event jde zase **stáhnout** ve stejném formátu (*Stáhnout konfiguraci*). Úpravy udělané v administraci se tak dají uložit a použít pro další hru.

Vlastní hry si držte mimo git, ve složce `games/` (je v `.gitignore`). Ukázka formátu je v [`example-game.json`](example-game.json). Bez konfigurace dostane event neutrální výchozí frakce, krycí jména, názvy aktů a texty triggerů ze `server/default-game.json`.

## Formát

Všechny sekce jsou nepovinné. Texty se zadávají v obou jazycích jako `{ "cs": "…", "en": "…" }`. Stačí jeden z nich.

```jsonc
{
  "name": "Název eventu",            // předvyplní se ve formuláři
  "startsAt": "2026-12-20",
  "lang": "cs",                       // jazyk eventu: hlášení a mise se uloží v něm
  "minFactionSize": 3,

  "factions": [                       // aspoň 2 běžné frakce, nezávislí volitelně
    { "key": "north", "name": { "cs": "Agentura Sever", "en": "North Agency" } },
    { "key": "independent", "name": { "cs": "Nezávislí", "en": "Independents" }, "independent": true }
  ],

  "agentNames": ["Kobra", "Sokol", "…"],  // krycí jména; když dojdou, použije se „Agent 001“

  "acts": [                           // názvy aktů; jejich počet = počet aktů, poslední probouzí spáče
    { "cs": "Rozehra", "en": "Opening" }
  ],

  "beats": [                          // hlášení Ústředí, vysílají se N minut po začátku aktu
    { "act": 1, "offsetMin": 0, "push": true, "text": { "cs": "…", "en": "…" } }
  ],

  "missions": [
    {
      "act": 2,
      "kind": "code",                 // manual (schvaluje Řídicí) | code (tajný kód / QR) | mole (odhalit nastrčeného dvojitého agenta)
      "scope": "all",                 // all | factions (jen běžné frakce) | independent
      "tag": "fragment",              // nepovinné: fragmenty se počítají do prémie na konci hry
      "reward": 6,
      "exclusive": true,              // jen první tým
      "hidden": false,
      "title": { "cs": "Fragment I" },
      "body": { "cs": "Kdo zadá kód první, drží fragment." }
    }
  ],

  "triggers": {                       // přepíše texty automatických událostí (%s / %d doplní server)
    "fragment_found": { "cs": "%s byl nalezen. Držitel neznámý." }
  },

  "players": ["Jana Nováková", "Petr Svoboda"]   // skutečná jména hráčů
}
```

Kódy misí typu `code` se generují při nahrání. Karty s QR kódy se tisknou na stránce *Tisk karet misí*.

### Klíče triggerů

| Klíč | Parametry |
| --- | --- |
| `first_hit` | – |
| `first_conviction` | jméno usvědčeného vraha |
| `epidemic` | – |
| `bailout` | frakce, částka |
| `runaway` | bohatnoucí frakce, nejchudší frakce, částka |
| `fragments_3`, `fragments_all` | – |
| `fragment_found` | název mise |
| `mole_found` | frakce |
| `quiet` | – |
| `end_bonus` | držitel, částka |
| `end_tie` | – |

## Co jde měnit kdy

| | Před hrou (příprava, výběr) | Během hry |
| --- | --- | --- |
| Název, termín, jazyk, min. velikost frakce | ano | ano |
| Názvy aktů, krycí jména, texty triggerů | ano | ano |
| Frakce | ano (přihlášky do frakcí se smažou) | ne |
| Hlášení a mise (nahradí se celé) | ano | ne, jen ruční úpravy na stránce *Příběh a mise* |
| Hráči (přidají se chybějící) | ano | ne |

Chybný soubor server odmítne s popisem chyby. Platnost lokálních konfigurací v `games/*/game.json` kontrolují i testy (`go test ./...`).
