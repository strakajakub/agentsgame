<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { factionName, clock, countdown, type FactionInfo } from '$lib/i18n.svelte';

	interface Beat {
		id: number;
		act: number;
		offsetMin: number;
		body: string;
		push: boolean;
		firedAt: number;
	}
	interface Mission {
		id: number;
		act: number;
		kind: 'manual' | 'code' | 'mole';
		scope: 'all' | 'factions' | 'independent';
		tag?: string;
		title: string;
		body: string;
		code?: string;
		reward: number;
		exclusive: boolean;
		hidden: boolean;
	}
	interface Claim {
		id: number;
		missionId: number;
		agentName: string;
		realName: string;
		factionId: number;
		answer: string;
		status: 'pending' | 'approved' | 'rejected';
		at: number;
	}
	interface Story {
		event: { id: number; name: string; phase: string; act: number; actStartedAt: number };
		actNames: string[];
		beats: Beat[];
		missions: Mission[];
		claims: Claim[];
		triggers: { key: string; at: number }[];
		factions: FactionInfo[];
		now: number;
	}

	const id = Number(page.params.id);
	let d = $state<Story | null>(null);
	const acts = $derived(Array.from({ length: Math.max(0, (d?.actNames.length ?? 1) - 1) }, (_, i) => i + 1));
	let error = $state('');
	let now = $state(Math.floor(Date.now() / 1000));

	let beatEdit = $state<Beat | null>(null);
	let missionEdit = $state<Mission | null>(null);

	async function load() {
		try {
			d = await api<Story>(`/admin/events/${id}/story`);
			now = d.now;
		} catch (e: any) {
			if (e?.status === 401) location.href = '/admin';
			error = e?.code ?? 'error';
		}
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const tick = setInterval(() => (now += 1), 1000);
		const poll = setInterval(load, 15000);
		return () => {
			stop();
			clearInterval(tick);
			clearInterval(poll);
		};
	});

	async function act(path: string, body: unknown = {}, method?: string): Promise<boolean> {
		error = '';
		try {
			await api(path, body, method);
			await load();
			return true;
		} catch (e: any) {
			error = e?.code ?? 'error';
			return false;
		}
	}

	const kindLabel: Record<string, string> = { manual: 'schvaluje Řídicí', code: 'kód / QR', mole: 'krtek (automaticky)' };
	const scopeLabel: Record<string, string> = { all: 'všichni', factions: 'jen frakce', independent: 'jen nezávislí' };

	function triggerLabel(key: string): string {
		const n = key.split('_').pop();
		if (key === 'first_hit') return 'První zásah jedem';
		if (key === 'first_conviction') return 'První usvědčený vrah';
		if (key === 'fragments_3') return 'Tři fragmenty nalezeny';
		if (key === 'fragments_all') return 'Všechny fragmenty rozebrány';
		if (key === 'end_bonus') return 'Prémie za fragmenty (konec hry)';
		if (key.startsWith('epidemic_')) return `Epidemie paralýzy (akt ${n})`;
		if (key.startsWith('runaway_')) return `Pomoc nejchudší frakci (akt ${n})`;
		if (key.startsWith('quiet_')) return `Podezřelé ticho (akt ${n})`;
		if (key.startsWith('bailout_')) return `Nouzová půjčka: ${fname(Number(n))}`;
		return key;
	}

	const fname = (fid: number) => (fid ? factionName(d?.factions.find((f) => f.id === fid)) : 'nezávislý');
	const missionTitle = (mid: number) => d?.missions.find((m) => m.id === mid)?.title ?? '?';
	const pending = $derived(d?.claims.filter((c) => c.status === 'pending') ?? []);
	const claimsOf = (mid: number) => d?.claims.filter((c) => c.missionId === mid) ?? [];
	const elapsed = $derived(d && d.event.actStartedAt ? now - d.event.actStartedAt : 0);
	const empty = $derived(d !== null && d.missions.length === 0 && d.beats.length === 0);
	let configInfo = $state('');

	// Upload a game configuration (JSON). Story, factions and players only before the game starts.
	async function importConfig(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		error = configInfo = '';
		if (!file) return;
		try {
			const config = JSON.parse(await file.text());
			if (!confirm(`Nahrát konfiguraci „${file.name}“? Hlášení a mise eventu se nahradí těmi ze souboru.`)) return;
			await api(`/admin/events/${id}/config`, { config });
			configInfo = 'Konfigurace nahrána.';
			await load();
		} catch (err) {
			const x = err as ApiError;
			if (err instanceof SyntaxError) error = 'Soubor není platný JSON.';
			else if (x?.code === 'game_running')
				error = 'Hra už běží: příběh, frakce a hráče už nejde nahradit (názvy aktů, krycí jména a texty triggerů ano). Upravte je ručně níže.';
			else if (x?.code === 'bad_config') error = `Konfigurace je chybná: ${x.detail ?? ''}`;
			else error = x?.code ?? 'error';
		} finally {
			input.value = '';
		}
	}

	function startAct(n: number) {
		const extra = n === acts.length ? `\nAkt ${n} je poslední: probudí spící agenty (dostanou náhodnou schopnost).` : '';
		if (confirm(`Zahájit akt ${n} – ${d?.actNames[n] ?? ''}?${extra}`)) act(`/admin/events/${id}/act`, { act: n });
	}

	function newBeat(a: number) {
		beatEdit = { id: 0, act: a, offsetMin: 0, body: '', push: false, firedAt: 0 };
	}
	async function saveBeat() {
		if (!beatEdit) return;
		const b = beatEdit;
		if (await act(`/admin/events/${id}/beats`, { id: b.id, act: Number(b.act), offsetMin: Number(b.offsetMin), body: b.body, push: b.push }))
			beatEdit = null;
	}
	function fireBeat(b: Beat) {
		if (confirm(`Odvysílat teď na Veřejnou?\n\n${b.body}`)) act(`/admin/beats/${b.id}/fire`);
	}
	function deleteBeat(b: Beat) {
		if (confirm('Smazat hlášení?')) act(`/admin/beats/${b.id}`, undefined, 'DELETE');
	}

	function newMission(a: number) {
		missionEdit = { id: 0, act: a, kind: 'manual', scope: 'all', tag: '', title: '', body: '', reward: 4, exclusive: false, hidden: false };
	}
	async function saveMission() {
		if (!missionEdit) return;
		const m = missionEdit;
		if (await act(`/admin/events/${id}/missions`, { ...m, act: Number(m.act), reward: Number(m.reward) })) missionEdit = null;
	}
	function toggleHidden(m: Mission) {
		act(`/admin/events/${id}/missions`, { ...m, hidden: !m.hidden });
	}
	async function deleteMission(m: Mission) {
		if (!confirm(`Smazat misi „${m.title}“?`)) return;
		await act(`/admin/missions/${m.id}`, undefined, 'DELETE');
		if (error === 'has_claims') error = 'Mise už byla splněna a vyplacena – nemažte ji, jen ji skryjte.';
	}
	function claim(c: Claim, approve: boolean) {
		act(`/admin/claims/${c.id}`, { approve });
	}
</script>

<main class="page wide">
	<p><a href={`/admin/${id}`}>← Event</a> · <a href={`/admin/${id}/dashboard`}>Dashboard</a> · <a href={`/admin/${id}/missions`} target="_blank">Tisk karet misí</a></p>
	{#if !d}
		<p class="muted">Načítám…</p>
	{:else}
		<div class="card">
			<div class="row">
				<h1 class="grow">Příběh a mise · {d.event.name}</h1>
				<span class="badge gold">{d.event.phase}</span>
			</div>
			{#if d.event.act > 0}
				<p>
					Probíhá <strong>akt {d.event.act} – {d.actNames[d.event.act]}</strong>
					{#if d.event.actStartedAt}<span class="muted"> · od {clock(d.event.actStartedAt)} ({countdown(elapsed)} min:s)</span>{/if}
				</p>
			{:else}
				<p class="muted">Akty začnou zápisem rolí (akt 1 se spustí sám).</p>
			{/if}
			{#if d.event.phase === 'game'}
				<div class="row">
					{#each acts as n (n)}
						<button class:ghost={n <= d.event.act} onclick={() => startAct(n)}>Zahájit akt {n} – {d.actNames[n]}</button>
					{/each}
				</div>
				<p class="muted">Hlášení aktu se vysílají sama podle minut od začátku aktu. Mise aktu se hráčům ukážou se začátkem aktu.</p>
			{/if}
			<div class="row" style="margin-top: 10px">
				<label class="btn ghost" style="margin: 0">
					Nahrát konfiguraci (JSON)
					<input type="file" accept=".json,application/json" onchange={importConfig} hidden />
				</label>
				<a class="btn ghost" href={`/api/admin/events/${id}/config`} download>Stáhnout konfiguraci</a>
			</div>
			<p class="muted">
				{#if empty}Event zatím nemá příběh ani mise – nahrajte konfiguraci hry, nebo je přidejte ručně níže.{:else}Úpravy z téhle stránky si
					uložte stažením konfigurace; soubor jde nahrát do dalšího eventu.{/if}
			</p>
			{#if configInfo}<p class="success">{configInfo}</p>{/if}
			{#if error}<p class="error">{error}</p>{/if}
		</div>

		<div class="card" class:attention={pending.length > 0}>
			<h2>Ke schválení ({pending.length})</h2>
			<ul class="list">
				{#each pending as c (c.id)}
					<li>
						<div class="row">
							<span class="grow">
								<strong>{missionTitle(c.missionId)}</strong> · {c.agentName} <span class="muted">({c.realName}, {fname(c.factionId)}, {clock(c.at)})</span>
								{#if c.answer}<div class="answer">„{c.answer}“</div>{/if}
							</span>
							<button onclick={() => claim(c, true)}>Schválit</button>
							<button class="ghost" onclick={() => claim(c, false)}>Zamítnout</button>
						</div>
					</li>
				{:else}
					<li class="muted">Nic nečeká.</li>
				{/each}
			</ul>
		</div>

		{#each acts as n (n)}
			<div class="card">
				<h2>Akt {n} – {d.actNames[n]} {#if n === d.event.act}<span class="badge gold">právě běží</span>{/if}</h2>

				<h3>Hlášení Ústředí</h3>
				<ul class="list">
					{#each d.beats.filter((b) => b.act === n) as b (b.id)}
						<li class="row">
							<span class="mono when">+{b.offsetMin} min</span>
							<span class="grow">
								{b.body}
								<div class="muted">
									{#if b.push}<span class="badge">push</span>{/if}
									{#if b.firedAt}odvysíláno {clock(b.firedAt)}
									{:else if n === d.event.act && d.event.actStartedAt}plán {clock(d.event.actStartedAt + b.offsetMin * 60)}
									{:else}čeká{/if}
								</div>
							</span>
							<span class="actions">
								<button class="ghost" title="Upravit" onclick={() => (beatEdit = { ...b })}>✎</button>
								<button class="ghost" title="Odvysílat teď" onclick={() => fireBeat(b)}>📣</button>
								<button class="ghost" title="Smazat" onclick={() => deleteBeat(b)}>✕</button>
							</span>
						</li>
					{:else}
						<li class="muted">Žádná hlášení.</li>
					{/each}
				</ul>
				{#if beatEdit && beatEdit.act === n}
					<div class="editor">
						<div class="row">
							<label for="bo" style="margin: 0">Minut od začátku aktu</label>
							<input id="bo" type="number" min="0" style="width: 90px" bind:value={beatEdit.offsetMin} />
							<label for="ba" style="margin: 0">Akt</label>
							<select id="ba" style="width: 80px" bind:value={beatEdit.act}>
								{#each acts as a (a)}<option value={a}>{a}</option>{/each}
							</select>
							<label class="check"><input type="checkbox" bind:checked={beatEdit.push} /> push notifikace</label>
						</div>
						<textarea maxlength="500" bind:value={beatEdit.body} placeholder="Ústředí oznamuje…"></textarea>
						<div class="row">
							<button disabled={!beatEdit.body.trim()} onclick={saveBeat}>Uložit</button>
							<button class="ghost" onclick={() => (beatEdit = null)}>Zrušit</button>
						</div>
					</div>
				{:else}
					<button class="ghost" onclick={() => newBeat(n)}>+ Hlášení</button>
				{/if}

				<h3 style="margin-top: 18px">Mise</h3>
				<ul class="list">
					{#each d.missions.filter((m) => m.act === n) as m (m.id)}
						{@const cl = claimsOf(m.id)}
						<li class:hiddenm={m.hidden}>
							<div class="row">
								<span class="grow">
									<strong>{m.title}</strong>
									<span class="badge gold">{m.reward} 🪙</span>
									<span class="badge">{kindLabel[m.kind]}</span>
									<span class="badge">{scopeLabel[m.scope]}</span>
									{#if m.exclusive}<span class="badge">jen první</span>{/if}
									{#if m.tag === 'fragment'}<span class="badge">fragment</span>{/if}
									{#if m.hidden}<span class="badge red">skrytá</span>{/if}
									<div class="muted">{m.body}</div>
									{#if m.code}<div>Kód: <span class="mono">{m.code}</span></div>{/if}
									<div class="muted">
										Splněno: {cl.filter((c) => c.status === 'approved').length}
										{#if cl.some((c) => c.status === 'approved')}
											({cl
												.filter((c) => c.status === 'approved')
												.map((c) => `${c.agentName} / ${fname(c.factionId)}`)
												.join(', ')})
										{/if}
										· čeká {cl.filter((c) => c.status === 'pending').length} · zamítnuto {cl.filter((c) => c.status === 'rejected').length}
									</div>
								</span>
								<span class="actions">
									<button class="ghost" title="Upravit" onclick={() => (missionEdit = { ...m })}>✎</button>
									<button class="ghost" title={m.hidden ? 'Zobrazit' : 'Skrýt'} onclick={() => toggleHidden(m)}>{m.hidden ? '👁' : '🙈'}</button>
									<button class="ghost" title="Smazat" onclick={() => deleteMission(m)}>✕</button>
								</span>
							</div>
						</li>
					{:else}
						<li class="muted">Žádné mise.</li>
					{/each}
				</ul>
				{#if missionEdit && missionEdit.act === n}
					<div class="editor">
						<label for="mt">Název</label>
						<input id="mt" maxlength="80" bind:value={missionEdit.title} />
						<label for="mb">Zadání</label>
						<textarea id="mb" bind:value={missionEdit.body}></textarea>
						<div class="row" style="margin-top: 8px">
							<label for="mk" style="margin: 0">Typ</label>
							<select id="mk" style="width: auto" bind:value={missionEdit.kind}>
								<option value="manual">schvaluje Řídicí</option>
								<option value="code">kód / QR</option>
								<option value="mole">krtek (automaticky)</option>
							</select>
							<label for="ms" style="margin: 0">Pro</label>
							<select id="ms" style="width: auto" bind:value={missionEdit.scope}>
								<option value="all">všechny</option>
								<option value="factions">jen frakce</option>
								<option value="independent">jen nezávislé</option>
							</select>
							<label for="mr" style="margin: 0">Odměna</label>
							<input id="mr" type="number" min="0" style="width: 80px" bind:value={missionEdit.reward} />
							<label for="ma" style="margin: 0">Akt</label>
							<select id="ma" style="width: 80px" bind:value={missionEdit.act}>
								{#each acts as a (a)}<option value={a}>{a}</option>{/each}
							</select>
						</div>
						<div class="row" style="margin-top: 8px">
							<label class="check"><input type="checkbox" bind:checked={missionEdit.exclusive} /> jen první tým</label>
							<label class="check"
								><input
									type="checkbox"
									checked={missionEdit.tag === 'fragment'}
									onchange={(e) => missionEdit && (missionEdit.tag = e.currentTarget.checked ? 'fragment' : '')}
								/> fragment</label
							>
							<label class="check"><input type="checkbox" bind:checked={missionEdit.hidden} /> skrytá</label>
						</div>
						<p class="muted">Odměna jde do pokladny skutečné frakce hráče, nezávislým do peněženky. Kód misí typu „kód“ se vygeneruje sám.</p>
						<div class="row">
							<button disabled={!missionEdit.title.trim()} onclick={saveMission}>Uložit</button>
							<button class="ghost" onclick={() => (missionEdit = null)}>Zrušit</button>
						</div>
					</div>
				{:else}
					<button class="ghost" onclick={() => newMission(n)}>+ Mise</button>
				{/if}
			</div>
		{/each}

		<div class="card">
			<h2>Automatické události</h2>
			<p class="muted">
				Spouští se samy: první zásah jedem, první usvědčený vrah, epidemie (3+ paralyzovaní), nouzová půjčka frakci pod 5 dukátů, pomoc
				nejchudší frakci při útěku lídra (od aktu 2), tři / všechny fragmenty, podezřelé ticho (20 min bez akce), prémie za fragmenty na konci. Texty jdou přepsat v konfiguraci hry (sekce triggers).
			</p>
			<ul class="list">
				{#each d.triggers as tr (tr.key)}
					<li class="row"><span class="grow">{triggerLabel(tr.key)}</span><span class="muted">{clock(tr.at)}</span></li>
				{:else}
					<li class="muted">Zatím nic.</li>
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
	.attention {
		border-color: var(--gold);
	}
	.answer {
		margin-top: 4px;
		font-style: italic;
	}
	.when {
		min-width: 70px;
		color: var(--gold);
	}
	.actions {
		white-space: nowrap;
	}
	.actions button {
		padding: 4px 8px;
	}
	.editor {
		margin-top: 10px;
		padding: 12px;
		border: 1px dashed var(--gold);
		border-radius: var(--radius);
	}
	.editor textarea {
		margin: 8px 0;
	}
	.check {
		display: flex;
		gap: 6px;
		align-items: center;
		margin: 0;
	}
	.check input {
		width: auto;
	}
	.hiddenm {
		opacity: 0.55;
	}
	.badge {
		margin-left: 4px;
	}
</style>
