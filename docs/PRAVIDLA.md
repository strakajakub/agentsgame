# Pravidla enginu

Platí pro každou hru bez ohledu na příběh. Obsah konkrétní hry (frakce, akty, hlášení, mise) je v konfiguraci, viz [KONFIGURACE.md](KONFIGURACE.md). Všechna čísla jsou konstanty na začátku `server/roles.go`, `server/abilities.go`, `server/story.go` a `server/game.go` a po zkušební hře se dají snadno doladit.

## Průběh

1. **Příprava:** Řídicí založí event (s konfigurací nebo bez ní), přidá hráče a vytiskne obálky s přihlašovacími QR.
2. **Výběr:** hráči volí frakci a dvě role a hlasují o zápisu. Zapíše se při 2/3 hlasů a dostatečně velkých frakcích, nebo při uzávěrce, nebo ručně.
3. **Hra:** zápisem rolí začne akt 1. Další akty spouští Řídicí ručně na stránce *Příběh a mise*. Hlášení aktu se vysílají sama N minut po jeho začátku a mise aktu se ukážou se začátkem aktu. Poslední akt probudí spáče.
4. **Konec:** *Ukončit hru* vyplatí prémii za fragmenty. Vyhrává frakce s nejvyšším majetkem.

## Mise

| Typ | Jak se plní |
| --- | --- |
| `code` | Hráč naskenuje QR z karty (Akce → Skener) nebo opíše kód. Ověří se a vyplatí hned. |
| `manual` | Hráč nahlásí splnění (volitelně s odpovědí) a Řídicí ji schválí nebo zamítne. Po zamítnutí to tým může zkusit znovu. |
| `mole` | Hráč zadá krycí jméno agenta nastrčeného do frakce, ve které sám vystupuje. Server ověří sám. Omyl = 10 min čekání. |

- **Tým** je skutečná frakce hráče. Nastrčený dvojitý agent plní mise pro svou pravou frakci. Nezávislý hráč je tým sám za sebe a odměna jde do jeho peněženky.
- Neexkluzivní misi splní každý tým jednou. Exkluzivní jen první tým.
- Mise s tagem `fragment` se na konci hry počítají: tým s nejvíc fragmenty (bez remízy) dostane **prémii 15**.

## Automatické události (triggery)

Server je kontroluje každých 10 s a oznamuje je jako hlášení Ústředí na Veřejné. Texty jde přepsat v konfiguraci.

| Událost | Podmínka | Efekt |
| --- | --- | --- |
| `first_hit` | první zásah jedem | varování |
| `first_conviction` | první usvědčený vrah | oznámení jména |
| `epidemic` | ≥ 3 paralyzovaní najednou (1× za akt) | oznámení; medici berou za léčbu dvojnásob, dokud epidemie trvá |
| `bailout` | pokladna frakce < 5 (1× za frakci) | +10 do pokladny |
| `runaway` | od aktu 2: lídr ≥ 1,4× druhého a o ≥ 20 víc (1× za akt) | nejchudší frakce +10 |
| `fragment_found` | každý nalezený fragment | oznámení |
| `fragments_3`, `fragments_all` | 3 / všechny fragmenty nalezeny | oznámení |
| `mole_found` | splněná mise typu `mole` | oznámení frakce |
| `quiet` | 20 min bez schopnosti a mise (1× za akt) | pošťouchnutí |
| `end_bonus`, `end_tie` | konec hry | prémie za fragmenty, nebo remíza |

## Role

Každý hráč má dvě role. Ceny platí hráč z peněženky a peníze odcházejí do banky Ústředí, tedy z ekonomiky ven.

| Role | Co dělá | Cena / omezení |
| --- | --- | --- |
| Šéf | Vidí role svých lidí, vyplácí z pokladny, nastrčí dvojitého agenta. Nedá se paralyzovat. | 1 na frakci |
| Dvojitý agent | Šéf ho nastrčí do cizí frakce s krycí rolí. Vidí obě frakce. | nesmí být šéf |
| Vrah | Aktivuje nálepky „jed“ skenem. Kdo nálepku na sobě naskenuje, je 30 min paralyzován. | 3 zdarma, další 8 |
| Svůdce | Po přípitku nebo dotyku zapíše oběť. Když ho do 10 min zapíše i oběť, svůdce zjistí krycí jméno a frakci oběti a oběť zjistí, že je svůdce. | – |
| Hacker | Čte kanál cizí frakce, jen pro čtení. | 4 / 10 min |
| Analytik | Skutečné jméno za krycím jménem. Chráněný cíl prověrku zablokuje. | 3 |
| Medik | Osobně vyléčí paralýzu. Sebe vyléčit nemůže. | 1× / 10 min, Ústředí platí 1 (při epidemii 2) |
| Bodyguard | Vezme jed za chráněnce (sám je paralyzován, ochrana končí) a blokuje analytiky. | změna 1× / 15 min |
| Kontrarozvědka | Vidí nepřátelské schopnosti mířící na jeho frakci. | odhalení pachatele 3 |
| Padělatel | Falešný průkaz s libovolným jménem a frakcí. Sken ho nerozezná od pravého. | 2, platí 20 min |
| Drbna | Podepíše Veřejnou jménem libovolné frakce. | – |
| Spáč | V posledním aktu se probudí s náhodnou schopností navíc. | – |

Pro všechny: identitní **průkaz** (QR v Akcích), **Přistihl jsem vraha** (správně +3, vrah přijde o nálepky a je veřejně usvědčen, omyl −10), **Byl jsem sveden**. Paralyzovaný hráč nemůže v aplikaci nic dělat.

## Ekonomika

- **Skóre frakce** = pokladna + peněženky jejích členů (podle skutečné frakce). Nezávislí soutěží každý sám za sebe.
- **Start:** agent 5, nezávislý 10, pokladna každé frakce 5 × počet všech hráčů (stejná pro všechny, menší frakce má víc na hlavu). Pro 24 hráčů (3 × 7 + 3 nezávislí) je to 120 na pokladnu, skóre frakce 155 a v oběhu 495 dukátů.
- **Přítoky** (Ústředí tiskne): start, mise, odměny za vrahy (nahlášení jedu +2, dopadení +3), léčba, nouzová pomoc, prémie za fragmenty, ruční úpravy.
- **Odtoky** (peníze mizí): poplatky za schopnosti, jed nad limit, křivá obvinění, ruční odebrání.
- **Přesuny** (celkové skóre se nemění): výplaty šéfa, převody mezi hráči. Převod do cizí frakce ale mění skóre frakcí.

Rozdíly mezi frakcemi dělají hlavně mise (desítky dukátů proti základu ~150). Schopnosti za 2–4 se vyplatí, když pomůžou k misi.

**Ladicí knoflíky během hry:**

- Šéfové nevyplácejí (dashboard: výplaty ≈ 0) → připomenout jim, že peníze v pokladně a v peněženkách mají pro skóre stejnou hodnotu.
- Nikdo neutrácí (spáleno ≈ 0) → schopnosti jsou drahé nebo neznámé; ceny v `server/roles.go`.
- Jedna frakce ujíždí → trigger `runaway` a ruční úpravy pokladen.
- Inflace z misí → snížit odměny dalších misí na stránce *Příběh a mise*.

## Dashboard Ústředí

`/admin/<id>/dashboard` se aktualizuje živě:

- **KPI:** peníze v oběhu, vytištěno/spáleno, výplaty šéfů, převody, paralyzovaní, mise, aktivita schopností, akt.
- **Frakce:** pokladna, peněženky, skóre, příjem z misí, fragmenty, útrata, výplaty, paralyzovaní, usvědčení.
- **Graf majetku v čase**, přítoky × odtoky podle kategorií.
- **Aktivita schopností** s krycími jmény, log hlášení a triggerů, nejbohatší a nejchudší peněženky.
