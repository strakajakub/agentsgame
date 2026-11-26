# Vlastní hry

Sem patří konfigurace konkrétních her: `games/<hra>/game.json` a třeba herní plán. Obsah složky je v `.gitignore`, do repozitáře jde jen tento soubor.

Formát popisuje [docs/KONFIGURACE.md](../docs/KONFIGURACE.md). Soubor nahrajete v administraci při zakládání eventu nebo na stránce *Příběh a mise*. Testy (`go test ./...` ve `server/`) kontrolují, že všechny `games/*/game.json` jsou platné.
