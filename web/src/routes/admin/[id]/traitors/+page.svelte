<script lang="ts">
	// Control room of a traitors game: one big button moves the game on, the rest is the truth.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { countdown, roleName } from '$lib/i18n.svelte';

	const id = Number(page.params.id);
	let d = $state<any>(null);
	let now = $state(0);
	let error = $state('');
	let traitors = $state(0);
	let names = $state('');
	let announce = $state('');
	let busy = $state(false);
	let showTruth = $state(false);
	let showPercent = $state(50);
	let stickers = $state<{ status: string }[]>([]);
	let stickerCount = $state(8);

	const phaseName: Record<string, string> = {
		'': 'před startem',
		task: 'Úkol',
		reward: 'Odměna (hlasování)',
		oracle: 'Orákulum',
		trial: 'Soud',
		night: 'Noc',
		ended: 'Konec hry'
	};
	const pollName: Record<string, string> = {
		reveal: 'Odtajnění (Řetěz)',
		reveal_true: 'Odtajnění (puzzle A, pravdivé)',
		immunity: 'Nedotknutelnost (puzzle B)',
		oracle: 'Orákulum',
		trial: 'Soud – poprava',
		murder: 'Zrádci – vražda',
		fake: 'Zrádci – koho falešně označit'
	};
	const taskLabel: Record<string, string> = { chain: 'Řetěz', puzzle: 'Puzzle A + B', toasts: 'Operace Přípitky' };
	const kindLabel: Record<string, string> = { chain1: 'Plakát Řetěz I', chain2: 'Plakát Řetěz II (náhradní / druhé místo)' };

	async function load() {
		try {
			d = await api(`/admin/events/${id}/traitors`);
			now = d.now;
			if (!traitors) traitors = d.defaultTraitors;
			stickers = (await api<{ stickers: { status: string }[] }>(`/admin/events/${id}/stickers`)).stickers;
		} catch (e: any) {
			if (e?.status === 401) location.href = '/admin';
			error = e?.code ?? 'error';
		}
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const tick = setInterval(() => (now += 1), 1000);
		const poll = setInterval(load, 10000);
		return () => {
			stop();
			clearInterval(tick);
			clearInterval(poll);
		};
	});

	async function act(fn: () => Promise<unknown>) {
		error = '';
		busy = true;
		try {
			await fn();
		} catch (e: any) {
			error = e?.code ?? 'error';
		} finally {
			busy = false;
			load();
		}
	}

	const start = () => confirm(`Spustit hru a vylosovat ${traitors} zrádce? Nejde to vrátit.`) && act(() => api(`/admin/events/${id}/traitors/start`, { traitors: Number(traitors), showPercent: Number(showPercent) }));
	const next = () => confirm(`Ukončit fázi „${phaseName[d.state.phase]}“ a pokračovat?`) && act(() => api(`/admin/events/${id}/traitors/next`, {}));
	const addPlayers = () =>
		act(async () => {
			await api(`/admin/events/${id}/players`, { names });
			names = '';
		});
	const say = () =>
		act(async () => {
			await api(`/admin/events/${id}/announce`, { body: announce });
			announce = '';
		});
	const life = (p: any) =>
		confirm(p.alive ? `Vyřadit hráče ${p.realName}?` : `Vrátit hráče ${p.realName} do hry?`) &&
		act(() => api(`/admin/players/${p.id}/life`, { alive: !p.alive }));
	const remove = (p: any) => confirm(`Smazat hráče ${p.realName}?`) && act(() => api(`/admin/players/${p.id}`, undefined, 'DELETE'));
	const hasAssassin = $derived((d?.abilities ?? []).includes('assassin'));
	const hasAbilities = $derived((d?.abilities ?? []).length > 0);
	const makeStickers = () => act(() => api(`/admin/events/${id}/stickers`, { count: Number(stickerCount) }));
	const nextPref: Record<string, string> = { '': 'traitor', traitor: 'faithful', faithful: '' };
	const prefMark: Record<string, string> = { '': '', traitor: ' 🗡', faithful: ' 🛡' };
	const setPref = (p: any) => act(() => api(`/admin/players/${p.id}/pref`, { pref: nextPref[p.pref ?? ''] }));
	const cure = (p: any) => act(() => api(`/admin/players/${p.id}/paralyze`, { minutes: 0 }));
	const saveNote = (kind: string, note: string) => act(() => api(`/admin/events/${id}/traitors/note`, { kind, note }));

	// What the organizer should do right now, and what the big button will cause.
	const todo = $derived.by(() => {
		if (!d) return [];
		const r = d.state.round;
		switch (d.state.phase) {
			case 'task':
				return [
					d.task.kind === 'chain' ? (r === 1 ? 'Řekněte, kde visí plakát Řetěz. ' : '') + 'Hráči se domlouvají, kdo půjde do řady, a skenují plakát. Platí oba plakáty (I i II). Věrný smí v kole skenovat jen jednou, zrádce opakovaně (vždy po 30 s).' : '',
					d.task.kind === 'puzzle' ? 'Dejte obálky s puzzle A a B na dva stoly. Složené puzzle ukáže kód, který hráč opíše do aplikace.' : '',
					d.task.kind === 'toasts' ? 'Vyzvěte všechny k přípitku. Každý si připije se třemi lidmi a oba to potvrdí v aplikaci.' : '',
					'Úkol běží, dokud ho neukončíte. Tlačítko „Další“ ho uzavře a otevře hlasování o odměně. Nesplněný úkol znamená žádnou odměnu (u Řetězu lživé odtajnění).'
				];
			case 'reward':
				return ['Hráči v aplikaci hlasují o agentním jménu. Počkejte, až odhlasuje většina (počet vidíte níže).', 'Tlačítko „Další“ hlasování uzavře a Ústředí samo vyhlásí výsledek na Veřejné.'];
			case 'oracle':
				return ['Hráči hlasují, na kterého agenta se zeptat orákula.', 'Tlačítko „Další“ zveřejní pravdivou odpověď a zahájí soud.'];
			case 'trial':
				return [
					'Svolejte všechny k debatě nahlas (asi 10 minut), pak vyzvěte k hlasování v aplikaci.',
					'Tlačítko „Další“ popraví hráče s nejvíc hlasy. Při shodě se otevře rozstřel a tlačítko stisknete ještě jednou.',
					'Popravenému dejte černou nálepku. Aplikace sama oznámí jeho agentní jméno a stranu.'
				];
			case 'night':
				return ['Zrádci tajně hlasují o oběti (průběh vidíte níže). Ostatní mají volno.', 'Tlačítko „Další“ oznámí oběť, případně stopu a prověřeného věrného, a zahájí další kolo. Oběti dejte černou nálepku.'];
			case 'ended':
				return ['Hra skončila. Výsledek a jména zrádců jsou na Veřejné i na plátně.'];
		}
		return [];
	});

	const left = $derived(d ? d.state.phaseStartedAt + d.phaseSeconds - now : 0);
	const started = $derived(!!d?.state.phase);
	const alive = $derived((d?.players ?? []).filter((p: any) => p.alive));
</script>

<main class="page wide">
	{#if !d}
		<p class="muted">Načítám… {error}</p>
	{:else}
		<p><a href={`/admin/${id}`}>← {d.event.name}</a></p>
		<div class="row links">
			<a class="btn" href={`/admin/${id}/checkin`} target="_blank">Přihlášení hráčů: QR na obrazovce</a>
			<a class="btn ghost" href={`/admin/${id}/tprint`} target="_blank">Tisk: plakát Řetěz</a>
			<a class="btn ghost" href={`/admin/${id}/print`} target="_blank">Tisk: jmenovky s QR (nepovinné)</a>
			{#if hasAssassin}<a class="btn ghost" href={`/admin/${id}/stickers`} target="_blank">Tisk: jedové nálepky</a>{/if}
			<a class="btn ghost" href={`/screen/${id}`} target="_blank">Plátno</a>
		</div>
		{#if error}<p class="error">{error}</p>{/if}

		{#if !started}
			<div class="card">
				<h1>Příprava hry</h1>
				<div class="todo">
					<b>Postup:</b>
					<ol>
						<li>Vložte jména hráčů a kliknutím na jméno označte přání (🗡 zrádce, 🛡 věrný).</li>
						<li>Vytiskněte plakát Řetěz (odkaz nahoře). Nic dalšího tisknout nemusíte.</li>
						<li>Až budou zapsaní všichni, otevřete „Přihlášení hráčů“ a nechte každého naskenovat jeho QR z obrazovky. U jména vidíte, kdo už je přihlášený.</li>
						<li>Vylepte plakát Řetěz a zapište dole, kde visí.</li>
						<li>Promítněte prezentaci a vysvětlete pravidla.</li>
						<li>Zkontrolujte počet zrádců a spusťte hru. Tím začíná 1. kolo.</li>
					</ol>
				</div>
				<p>Hráčů: <b>{d.players.length}</b>. Po startu už hráče přidat nejde.</p>
				<label for="names">Přidat hráče (jedno jméno na řádek)</label>
				<textarea id="names" bind:value={names} rows="5"></textarea>
				<button class="ghost" disabled={!names.trim() || busy} onclick={addPlayers}>Přidat</button>
				<p>
					{#each d.players as p (p.id)}
						<span class="badge" class:red={p.pref === 'traitor'} class:gold={p.pref === 'faithful'}
							><button class="pref" title="přání: klikáním měníte bez přání → chce být zrádce → chce být věrný" onclick={() => setPref(p)}>{p.realName}{prefMark[p.pref ?? '']}</button>
							<button class="x" title="smazat" onclick={() => remove(p)}>×</button></span
						>{' '}
					{/each}
				</p>
				<p class="muted">
					Přání hráče nastavíte kliknutím na jméno: 🗡 chce být zrádce, 🛡 chce být věrný, bez značky je mu to jedno. Los nejdřív obsadí zrádce z
					dobrovolníků a kdo zrádcem být nechce, přijde na řadu až jako poslední. Přání: {d.players.filter((p: any) => p.pref === 'traitor').length}× zrádce,
					{d.players.filter((p: any) => p.pref === 'faithful').length}× věrný.
				</p>
				{#if hasAssassin}
					<hr />
					<p>Jedové nálepky: <b>{stickers.length}</b> (doporučeno 2 na každých 6 hráčů a pár navíc, tedy asi {Math.ceil(d.players.length / 6) * 2 + 2}).</p>
					<div class="row">
						<input type="number" min="1" max="200" style="width: 90px" bind:value={stickerCount} />
						<button class="ghost" disabled={busy} onclick={makeStickers}>Vygenerovat nálepky</button>
					</div>
				{/if}
				<hr />
				<div class="row">
					<label for="tr">Počet zrádců</label>
					<input id="tr" type="number" min="1" style="width: 90px" bind:value={traitors} />
					<button disabled={busy || d.players.length < 4} onclick={start}>Spustit hru (los zrádců)</button>
				</div>
				<div class="row">
					<label for="sp">Prověření věrného: kolik % ostatních živých hráčů musí vidět jeho identitu</label>
					<input id="sp" type="number" min="10" max="100" step="5" style="width: 90px" bind:value={showPercent} />
				</div>
				<p class="help">Ústředí prověří nejvýš jednoho věrného za kolo (ráno) a každý se smí ukázat dvěma lidem za kolo. Nižší číslo pomáhá věrným (dřív se někdo prověří), vyšší zrádcům (věrný se musí ukázat víc lidem a spíš narazí na zrádce). Výchozích 50 % je vyvážený střed.</p>
				<p class="muted">Doporučeno {d.defaultTraitors}. Spusťte až ve chvíli, kdy jsou všichni přihlášení a znají pravidla: startem začíná 1. kolo.</p>
			</div>
		{:else}
			<div class="card main">
				<div class="row">
					<div class="grow">
						<h1>Kolo {d.state.round}/5 · {phaseName[d.state.phase]}</h1>
						<p class="muted">
							Úkol kola: {taskLabel[d.tasks?.[d.state.round]] ?? 'bez úkolu'}
							{#if d.state.phase !== 'ended'}· {left > 0 ? `zbývá asi ${countdown(left)}` : 'čas vypršel'}{/if}
						</p>
					</div>
					{#if d.state.phase === 'ended'}
						<span class="badge gold big">Vyhráli {d.state.winner === 'faithful' ? 'VĚRNÍ' : 'ZRÁDCI'}</span>
					{:else}
						<button class="go" disabled={busy} onclick={next}>
							Další: {phaseName[d.next.phase]}{d.next.round !== d.state.round ? ` (kolo ${d.next.round})` : ''} →
						</button>
					{/if}
				</div>
				<div class="todo">
					<b>Co teď:</b>
					<ul>
						{#each todo.filter(Boolean) as x (x)}<li>{x}</li>{/each}
					</ul>
				</div>
				<p>
					Ve hře <b>{alive.length}</b>: věrných {alive.filter((p: any) => p.side === 'faithful').length}, zrádců
					{alive.filter((p: any) => p.side === 'traitor').length}.
				</p>
			</div>

			{#if d.task.kind === 'chain' && d.state.phase !== 'ended'}
				<div class="card">
					<h2>Řetěz {d.task.chain.ok ? '✔ povedl se' : '✘ zatím ne'}</h2>
					<p class="help">Pořadí skenů. Červeně je zrádce: ten řadu věrných přeruší. Jakmile se řada jednou povede, už ji nic nezkazí. Tohle vidíte jen vy a zrádci.</p>
					<p>Potřeba {d.task.chain.need} věrných po sobě, aktuální řada {d.task.chain.streak}, skenů {d.task.chain.scans}.</p>
					<p>
						{#each d.task.scans as s, i (i)}
							<span class="badge" class:red={s.side === 'traitor'}>{i + 1}. {s.realName}</span>{' '}
						{/each}
					</p>
				</div>
			{:else if d.task.kind === 'puzzle'}
				<div class="card"><h2>Puzzle</h2><p>A: {d.task.a ? '✔ složeno' : '—'} · B: {d.task.b ? '✔ složeno' : '—'}</p></div>
			{:else if d.task.kind === 'toasts'}
				<div class="card"><h2>Přípitky</h2><p>Splněno má {d.task.percent} % živých (potřeba {d.task.quorum} %).</p></div>
			{/if}

			{#each d.polls as p (p.id)}
				<div class="card">
					<h2>{pollName[p.kind]}{p.runoff ? ' – rozstřel' : ''} · {p.votes}/{p.voters}</h2>
					<p class="help">Odhlasovalo {p.votes} z {p.voters} oprávněných. Průběžné počty vidíte vy (u tajných hlasování zrádců i zrádci); hlasování uzavře tlačítko „Další“.</p>
					<p>
						{#each p.tally as x (x.label)}
							<span class="badge">{x.label}{x.label !== x.realName && showTruth ? ` (${x.realName})` : ''}: {x.votes}</span>{' '}
						{:else}<span class="muted">zatím žádné hlasy</span>{/each}
					</p>
				</div>
			{/each}

			<div class="card">
				<h2>Hlášení Ústředí (ručně)</h2>
				<p class="help">Zpráva se objeví všem na Veřejné a na plátně, podepsaná Ústředím. Hodí se na stopy a organizační pokyny.</p>
				<div class="row">
					<input class="grow" bind:value={announce} maxlength="500" placeholder="Např. za pět minut začíná soud…" />
					<button disabled={!announce.trim() || busy} onclick={say}>Odeslat všem</button>
				</div>
			</div>
		{/if}

		<div class="card">
			<h2>Kde co je (poznámky pro vás)</h2>
			<p class="help">Jen pro vás, hráči to nevidí. Ukládá se samo po opuštění pole.</p>
			{#each Object.keys(kindLabel) as k (k)}
				<div class="row note">
					<span class="lbl">{kindLabel[k]}</span>
					<input class="grow" value={d.notes[k] ?? ''} placeholder="umístění…" onchange={(e) => saveNote(k, (e.currentTarget as HTMLInputElement).value)} />
				</div>
			{/each}
		</div>

		{#if started}
			<div class="card">
				<div class="row">
					<h2 class="grow">Hráči</h2>
					<label><input type="checkbox" bind:checked={showTruth} /> ukázat strany a agentní jména (pozor na plátno!)</label>
				</div>
				<p class="help">
					Skutečná pravda o hře. Strany a agentní jména jsou skryté, dokud nezaškrtnete políčko vpravo: nezapínejte ho, když vám někdo kouká přes rameno.
					Sloupec „Viděn“: kolika živým hráčům ukázal identitu / kolik je potřeba k prověření ({d.showPercent} %). ✅ = oficiálně prověřený věrný.
					„Vyřadit“ a „oživit“ jsou jen pro opravu omylu, běžně hráče vyřazuje hlasování.
				</p>
				<table>
					<thead>
						<tr><th>Hráč</th><th>Agent</th><th>Strana</th>{#if hasAbilities}<th>Schopnost</th>{/if}<th>Viděn</th><th>Stav</th><th></th></tr>
					</thead>
					<tbody>
						{#each d.players as p (p.id)}
							<tr class:dead={!p.alive}>
								<td>{p.realName}</td>
								<td>{showTruth || !p.alive ? p.agentName : '•••'}</td>
								<td class:tr={showTruth && p.side === 'traitor'}>{showTruth ? (p.side === 'traitor' ? 'ZRÁDCE' : 'věrný') : '•••'}</td>
								{#if hasAbilities}<td>{showTruth && p.ability ? roleName(p.ability) : showTruth ? '—' : '•••'}</td>{/if}
								<td>{p.seenBy}/{d.showNeeded}{p.verified ? ' ✅' : ''}</td>
								<td>
									{#if !p.alive}⬛ {p.deathKind === 'murdered' ? 'zavražděn' : p.deathKind === 'removed' ? 'vyřazen ručně' : 'popraven'}
									{:else if p.paralyzedUntil > now}paralýza {countdown(p.paralyzedUntil - now)}
									{:else}ve hře{/if}
									{#if showTruth && p.immune}· 🛡{/if}
									{#if showTruth && d.exposed?.includes(p.id) && p.alive}· ☠ ukázal se zrádci{/if}
								</td>
								<td>
									{#if p.alive && p.paralyzedUntil > now}<button class="ghost sm" onclick={() => cure(p)}>vyléčit</button>{/if}
									<button class="ghost sm" onclick={() => life(p)}>{p.alive ? 'vyřadit' : 'oživit'}</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	{/if}
</main>

<style>
	.wide {
		max-width: 980px;
	}
	.links {
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.main {
		border-color: var(--gold);
	}
	.todo {
		background: rgba(212, 175, 55, 0.08);
		border-radius: 8px;
		padding: 10px 14px;
		margin: 10px 0;
	}
	.todo ul,
	.todo ol {
		margin: 6px 0 0;
		padding-left: 20px;
	}
	.go {
		font-size: 1.2rem;
		padding: 18px 22px;
	}
	.big {
		font-size: 1.2rem;
		padding: 8px 14px;
	}
	.pref {
		background: none;
		border: 0;
		color: inherit;
		padding: 0;
		font: inherit;
		cursor: pointer;
	}
	.x {
		background: none;
		border: 0;
		color: var(--red);
		padding: 0 2px;
		cursor: pointer;
	}
	.dead td {
		opacity: 0.5;
	}
	td.tr {
		color: var(--red);
		font-weight: 700;
	}
	.sm {
		padding: 4px 8px;
		font-size: 0.8rem;
	}
	.note {
		margin: 6px 0;
	}
	.lbl {
		width: 230px;
		flex: none;
	}
	hr {
		border: 0;
		border-top: 1px solid var(--line);
		margin: 14px 0;
	}
</style>
