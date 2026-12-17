# Test organizátora (Playwright)

Projde celý večer z pohledu organizátora: přihlášení, založení hry, zápis hráčů,
výběr zrádců, přihlášení hráčů z obrazovky, veřejnou zeď na telefonu i na plátně
a celou hru až do konce. Používá nainstalovaný Chrome.

```bash
docker build -t agent-game-test . && docker run -d --rm --name agent-game-test -p 127.0.0.1:8095:8080 -e ADMIN_PASSWORD=tajne -e PUBLIC_URL=http://localhost:8095 agent-game-test
cd e2e && npm install && npm run org      # snímky a results.json v e2e/out
docker rm -f agent-game-test
```

Pouštějte jen proti zkušebnímu kontejneru: test zakládá hru a hraje ji do konce.
