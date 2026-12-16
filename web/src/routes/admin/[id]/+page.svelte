<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { roleName, factionName, countdown, clock, type FactionInfo } from '$lib/i18n.svelte';
	import PublicFeed, { type PublicMessage } from '$lib/PublicFeed.svelte';

	interface AdminPlayer {
		id: number;
		realName: string;
		token: string;
		agentName: string;
		agentCode: string;
		factionId: number;
		shownFactionId: number;
		chief: boolean;
		wallet: number;
		paralyzedUntil: number;
		roles: { role: string; cover?: string }[] | null;
		application: { factionId: number; role1: string; role2: string } | null;
		voted: boolean;
	}
	interface AdminFaction extends FactionInfo {
		treasury: number;
	}
	interface Detail {
		event: {
			id: number;
			name: string;
			phase: string;
			startsAt: string;
			selectionDeadline: number;
			minFactionSize: number;
			act: number;
			actStartedAt: number;
		};
		factions: AdminFaction[];
		players: AdminPlayer[];
		pending: { id: number; body: string; at: number }[];
		feed: PublicMessage[];
		selection: { votes: number; total: number; needed: number; factionsOk: boolean; canLock: boolean } | null;
		scores: { factionId: number; total: number }[] | null;
		now: number;
	}

	const id = Number(page.params.id);
	let d = $state<Detail | null>(null);
	let names = $state('');
	let minutes = $state(45);
	let announce = $state('');
	let error = $state('');
	let now = $state(Math.floor(Date.now() / 1000));

	let stickers = $state<{ code: string; status: string; assassin: string; victim: string; reporter: string }[]>([]);
	let stickerCount = $state(10);
	let pendingClaims = $state(0);
	let actNames = $state<string[]>([]);

	async function load() {
		try {
			d = await api<Detail>(`/admin/events/${id}`);
			now = d.now;
			stickers = (await api<{ stickers: typeof stickers }>(`/admin/events/${id}/stickers`)).stickers;
			const story = await api<{ claims: { status: string }[]; actNames: string[] }>(`/admin/events/${id}/story`);
			pendingClaims = story.claims.filter((c) => c.status === 'pending').length;
			actNames = story.actNames;
		} catch (e: any) {
			if (e?.status === 401) location.href = '/admin';
			error = e?.code ?? 'error';
		}
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const tick = setInterval(() => (now += 1), 1000);
		const poll = setInterval(load, 15000); // applications and pending guest posts
		return () => {
			stop();
			clearInterval(tick);
			clearInterval(poll);
		};
	});

	async function act(path: string, body: unknown = {}, method?: string) {
		error = '';
		try {
			await api(path, body, method);
			await load();
		} catch (e: any) {
			error = e?.code ?? 'error';
		}
	}

	const fname = (fid: number) => factionName(d?.factions.find((f) => f.id === fid));
	const joinUrl = (token: string) => `${location.origin}/join/${token}`;

	function money(p: AdminPlayer) {
		const v = prompt(`Úprava peněženky ${p.agentName} (záporné = odebrat):`, '5');
		if (v && Number(v)) act(`/admin/players/${p.id}/money`, { amount: Number(v), note: 'Ústředí' });
	}
	function factionMoney(f: AdminFaction) {
		const v = prompt(`Úprava pokladny ${factionName(f)} (záporné = odebrat):`, '10');
		if (v && Number(v)) act(`/admin/factions/${f.id}/money`, { amount: Number(v), note: 'Ústředí' });
	}
	function paralyze(p: AdminPlayer) {
		const v = prompt(`Paralyzovat ${p.agentName} na kolik minut? (0 = zrušit)`, '30');
		if (v !== null) act(`/admin/players/${p.id}/paralyze`, { minutes: Number(v) });
	}
	function remove(p: AdminPlayer) {
		if (confirm(`Smazat hráče ${p.realName}?`)) act(`/admin/players/${p.id}`, undefined, 'DELETE');
	}
	function copy(text: string) {
		navigator.clipboard?.writeText(text);
	}
</script>

<main class="page wide">
	{#if !d}
		<p class="muted">Načítám…</p>
	{:else}
		<p><a href="/admin">← Eventy</a></p>
		<div class="card">
			<div class="row">
				<h1 class="grow">{d.event.name}</h1>
				<span class="badge gold">{d.event.phase}</span>
			</div>
			<div class="row">
				{#if (d.event as any).mode === 'traitors'}<a class="btn" href={`/admin/${id}/traitors`}>🗡 Řízení hry Zrádci</a>{/if}
				<a class="btn ghost" href={`/admin/${id}/print`} target="_blank">Tisk obálek</a>
				<a class="btn ghost" href={`/screen/${id}`} target="_blank">Plátno</a>
				<a class="btn ghost" href={`/public/${id}`} target="_blank">Veřejná (pro všechny)</a>
				<a class="btn ghost" href={`/admin/${id}/dashboard`} target="_blank">Dashboard</a>
				<a class="btn ghost" href={`/admin/${id}/story`}>Příběh a mise{#if pendingClaims}&nbsp;<span class="badge gold">{pendingClaims}</span>{/if}</a>
				<a class="btn ghost" href={`/admin/${id}/missions`} target="_blank">Tisk karet misí</a>
			</div>
		</div>

		<div class="card">
			<h2>Řízení fáze</h2>
			{#if d.event.phase === 'setup'}
				<div class="row">
					<label for="min" style="margin: 0">Výběr potrvá max. (min)</label>
					<input id="min" type="number" style="width: 90px" bind:value={minutes} />
					<button onclick={() => act(`/admin/events/${id}/phase`, { phase: 'selection', minutes: Number(minutes) })}>Spustit výběr frakcí a rolí</button>
				</div>
			{:else if d.event.phase === 'selection' && d.selection}
				<p>
					Hlasy pro zápis: <strong>{d.selection.votes} / {d.selection.total}</strong> (potřeba {d.selection.needed}) ·
					frakce {d.selection.factionsOk ? 'OK' : `pod minimem ${d.event.minFactionSize}`} ·
					uzávěrka za {countdown(d.event.selectionDeadline - now)}
				</p>
				<button onclick={() => confirm('Zapsat přihlášky a spustit hru?') && act(`/admin/events/${id}/lock`)}>Zapsat role teď</button>
			{:else if d.event.phase === 'game'}
				<p>
					Probíhá <strong>akt {d.event.act}{actNames[d.event.act] ? ` – ${actNames[d.event.act]}` : ''}</strong>
					{#if d.event.actStartedAt}<span class="muted">(od {clock(d.event.actStartedAt)})</span>{/if}
					· <a href={`/admin/${id}/story`}>řídit akty a mise →</a>
				</p>
				<button class="danger" onclick={() => confirm('Ukončit operaci? Rozdá se prémie za fragmenty.') && act(`/admin/events/${id}/phase`, { phase: 'ended' })}>Ukončit hru</button>
			{:else if d.event.phase === 'ended'}
				<button class="ghost" onclick={() => act(`/admin/events/${id}/phase`, { phase: 'game' })}>Znovu otevřít hru</button>
			{/if}
			{#if error}<p class="error">{error}</p>{/if}
		</div>

		<div class="card">
			<h2>Frakce</h2>
			<table>
				<thead><tr><th>Frakce</th><th>Pokladna</th><th>Majetek celkem</th><th></th></tr></thead>
				<tbody>
					{#each d.factions as f (f.id)}
						<tr>
							<td>{factionName(f)}</td>
							<td>{f.independent ? '—' : f.treasury}</td>
							<td>{d.scores?.find((s) => s.factionId === f.id)?.total ?? '—'}</td>
							<td>{#if !f.independent}<button class="ghost" onclick={() => factionMoney(f)}>±</button>{/if}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>

		<div class="card">
			<h2>Hráči ({d.players.length})</h2>
			<div class="scroll">
				<table>
					<thead>
						<tr><th>Hráč</th><th>Agent</th><th>Kód</th><th>Frakce</th><th>Role</th><th>Peníze</th><th></th></tr>
					</thead>
					<tbody>
						{#each d.players as p (p.id)}
							<tr>
								<td>{p.realName}</td>
								<td>
									{p.agentName}
									{#if p.chief}<span class="badge gold">šéf</span>{/if}
									{#if p.paralyzedUntil > now}<span class="badge red">{countdown(p.paralyzedUntil - now)}</span>{/if}
								</td>
								<td class="mono">{p.agentCode}</td>
								<td>
									{#if p.factionId}
										{fname(p.factionId)}
										{#if p.shownFactionId}<div class="muted">nastrčen: {fname(p.shownFactionId)}</div>{/if}
									{:else if p.application}
										<span class="muted">→ {fname(p.application.factionId)}</span>
									{/if}
									{#if p.voted}<span class="badge">hlasoval</span>{/if}
								</td>
								<td>
									{#if p.roles?.length}
										{p.roles.map((r) => roleName(r.role) + (r.cover ? ` (${roleName(r.cover)})` : '')).join(', ')}
									{:else if p.application}
										<span class="muted">{roleName(p.application.role1)}, {roleName(p.application.role2)}</span>
									{/if}
								</td>
								<td>{p.wallet}</td>
								<td class="actions">
									<button class="ghost" title="Zkopírovat přihlašovací odkaz" onclick={() => copy(joinUrl(p.token))}>🔗</button>
									{#if d.event.phase === 'game'}
										<button class="ghost" title="Peníze" onclick={() => money(p)}>±</button>
										<button class="ghost" title="Paralýza" onclick={() => paralyze(p)}>⏸</button>
									{/if}
									{#if d.event.phase === 'setup' || d.event.phase === 'selection'}
										<button class="ghost" title="Smazat" onclick={() => remove(p)}>✕</button>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
			{#if d.event.phase === 'setup' || d.event.phase === 'selection'}
				<label for="names">Přidat hráče (jedno jméno na řádek)</label>
				<textarea id="names" bind:value={names}></textarea>
				<button
					style="margin-top: 8px"
					disabled={!names.trim()}
					onclick={async () => {
						await act(`/admin/events/${id}/players`, { names });
						names = '';
					}}>Přidat</button
				>
			{/if}
		</div>

		<div class="card">
			<h2>Nálepky „jed“ ({stickers.length})</h2>
			<p class="muted">
				Doporučeno: 3 × počet vrahů + 10 na prodej. Neaktivované: {stickers.filter((s) => s.status === 'free').length},
				připravené: {stickers.filter((s) => s.status === 'armed' || s.status === 'reported').length},
				zasáhly: {stickers.filter((s) => s.status === 'used').length}.
			</p>
			<div class="row">
				<input type="number" min="1" max="200" style="width: 100px" bind:value={stickerCount} />
				<button onclick={() => act(`/admin/events/${id}/stickers`, { count: Number(stickerCount) })}>Vygenerovat</button>
				<a class="btn ghost" href={`/admin/${id}/stickers`} target="_blank">Tisk nálepek</a>
			</div>
			{#if stickers.some((s) => s.assassin)}
				<table style="margin-top: 10px">
					<thead><tr><th>Kód</th><th>Stav</th><th>Vrah</th><th>Oběť</th><th>Nahlásil</th></tr></thead>
					<tbody>
						{#each stickers.filter((s) => s.assassin) as s (s.code)}
							<tr><td class="mono">{s.code}</td><td>{s.status}</td><td>{s.assassin}</td><td>{s.victim}</td><td>{s.reporter}</td></tr>
						{/each}
					</tbody>
				</table>
			{/if}
		</div>

		<div class="card">
			<h2>Ke schválení (Veřejná od nehráčů)</h2>
			<ul class="list">
				{#each d.pending as m (m.id)}
					<li class="row">
						<span class="grow">{m.body} <span class="muted">{clock(m.at)}</span></span>
						<button onclick={() => act(`/admin/messages/${m.id}/moderate`, { action: 'approve' })}>Schválit</button>
						<button class="ghost" onclick={() => act(`/admin/messages/${m.id}/moderate`, { action: 'hide' })}>Skrýt</button>
					</li>
				{:else}
					<li class="muted">Nic nečeká.</li>
				{/each}
			</ul>
		</div>

		<div class="card">
			<h2>Hlášení Ústředí</h2>
			<textarea bind:value={announce} maxlength="500" placeholder="Agenti, Ústředí oznamuje…"></textarea>
			<button
				style="margin-top: 8px"
				disabled={!announce.trim()}
				onclick={async () => {
					await act(`/admin/events/${id}/announce`, { body: announce });
					announce = '';
				}}>Odvysílat</button
			>
			<h2 style="margin-top: 16px">Veřejná</h2>
			<ul class="list">
				{#each d.feed as m (m.id)}
					<li class="row">
						<span class="grow"><PublicFeed messages={[m]} factions={d.factions} {now} /></span>
						<button class="ghost" onclick={() => act(`/admin/messages/${m.id}/moderate`, { action: 'hide' })}>Skrýt</button>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</main>

<style>
	.wide {
		max-width: 1100px;
		padding-bottom: 40px;
	}
	.scroll {
		overflow-x: auto;
	}
	.actions {
		white-space: nowrap;
	}
	.actions button {
		padding: 4px 8px;
	}
</style>
