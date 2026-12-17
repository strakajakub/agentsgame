// Organizer's whole evening in Playwright: login, players, traitor choice, check-in, a full game to the end.
import { chromium, devices } from 'playwright-core';
import fs from 'node:fs';
const B = process.argv[2], OUT = process.argv[3];
fs.mkdirSync(OUT, { recursive: true });
const results = [];
const check = (name, ok, detail = '') => { results.push([ok ? 'OK' : 'FAIL', name, detail]); console.log(ok ? 'OK  ' : 'FAIL', name, ok ? '' : detail); };
const sees = async (page, text, timeout = 8000) => { try { await page.getByText(text, { exact: false }).first().waitFor({ timeout }); return true; } catch { return false; } };
const errs = {};
const watch = (name, page) => { errs[name] = []; page.on('pageerror', (e) => errs[name].push(String(e))); };
async function pl(token, method, path, body) {
  const r = await fetch(B + '/api' + path, { method, headers: { 'Content-Type': 'application/json', Cookie: 'ag_player=' + token }, body: body ? JSON.stringify(body) : undefined });
  return { status: r.status, body: await r.json().catch(() => ({})) };
}

const browser = await chromium.launch({ channel: 'chrome', headless: true });
const pc = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'cs-CZ' });
const admin = await pc.newPage(); watch('řídicí stránka', admin);
admin.on('dialog', (d) => d.accept());
const state = async () => (await pc.request.get(`${B}/api/admin/events/${id}/traitors`)).json();
let id = 0;

// ---- login
await admin.goto(B + '/admin');
await admin.fill('#pw', 'spatne'); await admin.click('text=Přihlásit');
check('přihlášení: špatné heslo je odmítnuto', await sees(admin, 'Špatné heslo'));
await admin.fill('#pw', 'tajne'); await admin.click('text=Přihlásit');
check('přihlášení: správné heslo pustí dál', await sees(admin, 'Nový event'));

// ---- new game
await admin.selectOption('#mode', 'traitors'); await admin.fill('#n', 'Org test');
await admin.click('text=Vytvořit event'); await admin.waitForURL(/\/admin\/\d+\/traitors/);
id = Number(admin.url().match(/admin\/(\d+)/)[1]);
check('nová hra: otevře se příprava hry Zrádci', await sees(admin, 'Příprava hry'));

// ---- players
const names = ['Anna', 'Boris', 'Cyril', 'Dana', 'Emil', 'Filip', 'Gita', 'Hana', 'Ivan', 'Jana', 'Karel', 'Lenka', 'Navíc'];
await admin.fill('#names', names.join('\n')); await admin.click('button:has-text("Přidat")');
check('hráči: 13 jmen se zapíše', await sees(admin, 'Hráčů: 13'));
await admin.locator('.badge', { hasText: 'Navíc' }).locator('button.x').click();
check('hráči: smazání hráče před startem', await sees(admin, 'Hráčů: 12'));
for (const n of ['Anna', 'Boris', 'Cyril']) { await admin.locator('button.pref', { hasText: n }).click(); await admin.locator('button.pref', { hasText: n + ' 🗡' }).waitFor(); }
await admin.locator('button.pref', { hasText: 'Dana' }).click(); await admin.locator('button.pref', { hasText: 'Dana 🗡' }).waitFor();
await admin.locator('button.pref', { hasText: 'Dana' }).click();
check('přání: tři zrádci a jeden věrný jsou označení', await sees(admin, '3× zrádce') && await sees(admin, '1× věrný') && await sees(admin, 'Dana 🛡'));
const note = admin.locator('input[placeholder="umístění…"]').first();
await note.fill('u baru vlevo'); await note.blur(); await admin.waitForTimeout(600); await admin.reload();
check('poznámka „kde co je“ se uloží', (await sees(admin, 'Příprava hry')) && (await admin.locator('input[placeholder="umístění…"]').first().inputValue()) === 'u baru vlevo');
check('počet zrádců: pro 12 hráčů navrženo 3', (await admin.inputValue('#tr')) === '3');
await admin.screenshot({ path: OUT + '/01-priprava.png', fullPage: true });

// ---- poster to print
const print = await pc.newPage(); watch('tisk plakátu', print);
await print.goto(`${B}/admin/${id}/tprint`);
check('tisk: plakát Řetěz má QR kód', (await sees(print, 'Řetěz')) && (await print.locator('img, svg, canvas').count()) > 0);
await print.screenshot({ path: OUT + '/02-plakat.png', fullPage: true }); await print.close();

// ---- check-in from the screen + phones
const checkin = await pc.newPage(); watch('přihlašovací obrazovka', checkin);
await checkin.goto(`${B}/admin/${id}/checkin`);
await checkin.getByRole('button', { name: 'Anna' }).first().click();
check('přihlášení hráčů: po kliknutí na jméno je vidět QR', await checkin.locator('main img').first().isVisible().catch(() => false));
let st = await state();
const phones = {};
for (const p of st.players) {
  const ctx = await browser.newContext({ ...devices['Pixel 7'], locale: 'cs-CZ' });
  const page = await ctx.newPage(); watch('telefon ' + p.realName, page);
  await page.goto(`${B}/join/${p.token}`); await page.waitForURL(/\/app/, { timeout: 8000 }).catch(() => {});
  if (p.realName === 'Anna' || p.realName === 'Emil') phones[p.realName] = page; else await ctx.close();
}
check('přihlášení hráčů: obrazovka ukazuje 12 z 12', await sees(checkin, '12 z 12'));
await checkin.screenshot({ path: OUT + '/03-prihlaseni.png' }); await checkin.close();

// ---- start: the three volunteers become the traitors
await admin.reload(); await sees(admin, 'Příprava hry');
await admin.click('text=Spustit hru (los zrádců)');
check('start: začne kolo 1, fáze Úkol', await sees(admin, 'Kolo 1/5 · Úkol'));
st = await state();
const tr = st.players.filter((p) => p.side === 'traitor').map((p) => p.realName).sort();
check('výběr zrádců: zrádci jsou přesně ti tři označení', tr.join(',') === 'Anna,Boris,Cyril', tr.join(','));
check('výběr zrádců: kdo chtěl být věrný, je věrný', st.players.find((p) => p.realName === 'Dana').side === 'faithful');
check('řídicí stránka: strany jsou skryté, dokud je neodkryjete', !(await admin.locator('td', { hasText: 'ZRÁDCE' }).count()));
await admin.locator('input[type=checkbox]').check();
check('řídicí stránka: po odkrytí ukáže tři zrádce', (await admin.locator('td', { hasText: 'ZRÁDCE' }).count()) === 3);
await admin.locator('input[type=checkbox]').uncheck();

// ---- public wall: on the big screen and on players' phones
const screen = await pc.newPage(); watch('plátno', screen); await screen.goto(`${B}/screen/${id}`);
const emil = phones.Emil, anna = phones.Anna;
await emil.goto(B + '/app/t'); await emil.getByRole('link', { name: 'Veřejná' }).click();
check('telefon: záložka Veřejná otevře zeď', await sees(emil, 'Odeslat'));
await admin.locator('input[placeholder^="Např."]').fill('Zkouška hlášení Ústředí'); await admin.click('text=Odeslat všem');
check('hlášení Ústředí: dorazí živě na telefon hráče', await sees(emil, 'Zkouška hlášení Ústředí'));
check('hlášení Ústředí: je i na plátně', await sees(screen, 'Zkouška hlášení Ústředí'));
await emil.locator('textarea').fill('Ahoj z telefonu'); await emil.getByRole('button', { name: 'Odeslat' }).click();
check('veřejná zeď: příspěvek hráče je na plátně', await sees(screen, 'Ahoj z telefonu'));
check('veřejná zeď: příspěvek hráče vidí i jiný hráč na telefonu', (await anna.goto(B + '/app/t/board'), await sees(anna, 'Ahoj z telefonu')));
await emil.screenshot({ path: OUT + '/04-telefon-verejna.png' });
await screen.screenshot({ path: OUT + '/05-platno.png' });

// ---- the game itself, moved on only by the big button
const by = (n) => st.players.find((p) => p.realName === n);
const alive = () => st.players.filter((p) => p.alive);
const next = async (expect) => { await admin.locator('button.go').click(); const ok = await sees(admin, expect); st = await state(); return ok; };
const voteAll = async (kind, pick, who = alive()) => {
  let n = 0;
  for (const p of who) {
    const poll = (await pl(p.token, 'GET', '/t/polls')).body.polls?.find((x) => x.kind === kind && x.canVote);
    if (!poll) continue;
    const key = pick(poll, p); if (!key) continue;
    if ((await pl(p.token, 'POST', `/t/polls/${poll.id}/vote`, { key })).status === 200) n++;
  }
  return n;
};
const order = ['Anna', 'Boris', 'Cyril'];
let ended = false;
for (let round = 1; round <= 5 && !ended; round++) {
  // task: enough faithful scan the poster in a row
  const faithful = alive().filter((p) => p.side === 'faithful');
  for (const p of faithful.slice(0, st.task.chain.need)) await pl(p.token, 'POST', '/scan', { code: st.codes.chain1 });
  check(`kolo ${round}: řídicí stránka ukáže povedený Řetěz`, await sees(admin, 'povedl se'));
  if (round === 2) {
    const row = admin.locator('tr', { hasText: 'Dana' });
    await row.getByRole('button', { name: 'vyřadit' }).click();
    check('ruční vyřazení: v tabulce „vyřazen ručně“', await sees(admin, 'vyřazen ručně'));
    check('ruční vyřazení: hráči vidí „vyřazen(a) organizátorem“', (await emil.goto(B + '/app/t'), await sees(emil, 'organizátorem')));
    await row.getByRole('button', { name: 'oživit' }).click();
    await admin.waitForTimeout(800); st = await state();
    check('oživení: hráč je zpět ve hře', by('Dana').alive === true && !(await admin.getByText('vyřazen ručně').count()));
  }
  check(`kolo ${round}: Další → Odměna`, await next(`Kolo ${round}/5 · Odměna`));
  const nv = await voteAll('reveal', (poll) => poll.candidates[0]?.key);
  check(`kolo ${round}: hlasy o odtajnění jsou vidět v řídicí stránce`, nv > 0 && await sees(admin, `· ${nv}/`), 'hlasů ' + nv);
  if (round === 2 || round === 4) {
    check(`kolo ${round}: Další → Orákulum`, await next(`Kolo ${round}/5 · Orákulum`));
    await voteAll('oracle', (poll) => poll.candidates[0]?.key);
  }
  check(`kolo ${round}: Další → Soud`, await next(`Kolo ${round}/5 · Soud`));
  const target = by(order[round - 1]);
  if (round === 1) {
    // a tie first: half for the traitor, half for a faithful
    const a = alive();
    await voteAll('trial', () => String(target.id), a.slice(0, 6));
    await voteAll('trial', () => String(by('Karel').id), a.slice(6));
    await admin.locator('button.go').click();
    check('soud: při shodě se otevře rozstřel', await sees(admin, 'rozstřel'));
    st = await state();
  }
  await voteAll('trial', () => String(target.id));
  await admin.locator('button.go').click();
  ended = await sees(admin, 'Vyhráli', round === 3 ? 8000 : 1500);
  st = await state();
  check(`kolo ${round}: poprava hráče ${target.realName}`, by(target.realName).alive === false && by(target.realName).deathKind !== 'murdered', JSON.stringify(by(target.realName)));
  if (ended) break;
  check(`kolo ${round}: po soudu následuje Noc`, await sees(admin, `Kolo ${round}/5 · Noc`));
  if (round === 1) { await emil.goto(B + '/app/t'); check('telefon: popravený je v seznamu vyřazených se stranou', await sees(emil, 'Anna')); }
  const victim = alive().filter((p) => p.side === 'faithful' && p.realName !== 'Emil' && p.realName !== 'Dana').pop();
  const mv = await voteAll('murder', () => String(victim.id), alive().filter((p) => p.side === 'traitor'));
  check(`kolo ${round}: zrádci hlasují o vraždě (${mv} hlasů)`, mv > 0 && await sees(admin, 'Zrádci – vražda'));
  check(`kolo ${round}: Další → kolo ${round + 1}`, await next(`Kolo ${round + 1}/5 · Úkol`));
  check(`kolo ${round}: oběť ${victim.realName} je zavražděná`, by(victim.realName).deathKind === 'murdered');
}
check('konec: po popravě posledního zrádce vyhráli věrní', ended && await sees(admin, 'Vyhráli VĚRNÍ'));
check('konec: plátno vyhlásí vítěze a jména zrádců', (await sees(screen, 'Anna (')) && (await sees(screen, 'Boris (')) && (await sees(screen, 'Cyril (')));
await emil.goto(B + '/app/t');
check('konec: hráč na telefonu vidí výsledek', await sees(emil, 'Věrní') || await sees(emil, 'věrní'));
await admin.screenshot({ path: OUT + '/06-konec-ridici.png', fullPage: true });
await screen.screenshot({ path: OUT + '/07-konec-platno.png' });
await emil.screenshot({ path: OUT + '/08-konec-telefon.png' });
for (const [n, e] of Object.entries(errs)) if (e.length) check('bez chyb JavaScriptu: ' + n, false, e.slice(0, 2).join(' / '));
check('bez chyb JavaScriptu na všech stránkách', Object.values(errs).every((e) => !e.length));
fs.writeFileSync(OUT + '/results.json', JSON.stringify(results, null, 1));
console.log(`\n${results.filter((r) => r[0] === 'OK').length} OK, ${results.filter((r) => r[0] !== 'OK').length} FAIL`);
await browser.close();
