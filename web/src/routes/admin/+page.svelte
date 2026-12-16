<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api';

	interface EventRow {
		id: number;
		name: string;
		startsAt: string;
		phase: string;
		mode?: string;
	}

	let authed = $state<boolean | null>(null);
	let password = $state('');
	let error = $state('');
	let events = $state<EventRow[]>([]);
	let name = $state('');
	let startsAt = $state('');
	let lang = $state('cs');
	let minFactionSize = $state(3);
	let mode = $state('traitors');
	let config = $state<Record<string, unknown> | null>(null);
	let configInfo = $state('');

	async function load() {
		try {
			events = (await api<{ events: EventRow[] }>('/admin/events')).events;
			authed = true;
		} catch (e) {
			if (e instanceof ApiError && e.status === 401) authed = false;
		}
	}

	onMount(load);

	async function login() {
		error = '';
		try {
			await api('/admin/login', { password });
			await load();
		} catch {
			error = 'Špatné heslo.';
		}
	}

	// A game configuration (JSON) brings factions, code names, acts, announcements, missions and players.
	async function pickConfig(e: Event) {
		const file = (e.currentTarget as HTMLInputElement).files?.[0];
		error = configInfo = '';
		config = null;
		if (!file) return;
		try {
			const c = JSON.parse(await file.text());
			config = c;
			if (c.name) name = c.name;
			if (c.startsAt) startsAt = c.startsAt;
			if (c.lang) lang = c.lang;
			if (c.minFactionSize) minFactionSize = c.minFactionSize;
			const n = (k: string) => (Array.isArray(c[k]) ? c[k].length : 0);
			configInfo = `Frakce ${n('factions') || 'výchozí'}, akty ${n('acts') || 'výchozí'}, hlášení ${n('beats')}, mise ${n('missions')}, hráči ${n('players')}.`;
		} catch {
			error = 'Soubor není platný JSON.';
		}
	}

	async function create() {
		error = '';
		try {
			const { id } = await api<{ id: number }>('/admin/events', { name, startsAt, lang, minFactionSize: Number(minFactionSize), config, mode });
			location.href = mode === 'traitors' ? `/admin/${id}/traitors` : `/admin/${id}`;
		} catch (e) {
			error = configError(e);
		}
	}

	function configError(e: unknown): string {
		const x = e as ApiError;
		return x?.code === 'bad_config' ? `Konfigurace je chybná: ${x.detail ?? ''}` : (x?.code ?? 'error');
	}
</script>

<main class="page">
	<h1>Řídicí – Ústředí</h1>
	{#if authed === false}
		<div class="card">
			<label for="pw">Heslo Řídicího</label>
			<input id="pw" type="password" bind:value={password} onkeydown={(e) => e.key === 'Enter' && login()} />
			<button style="margin-top: 12px" onclick={login}>Přihlásit</button>
			{#if error}<p class="error">{error}</p>{/if}
		</div>
	{:else if authed}
		<div class="card">
			<h2>Eventy</h2>
			<ul class="list">
				{#each events as e (e.id)}
					<li class="row">
						<a class="grow" href={e.mode === 'traitors' ? `/admin/${e.id}/traitors` : `/admin/${e.id}`}>{e.name}</a>
						{#if e.mode === 'traitors'}<span class="badge gold">Zrádci</span>{/if}
						<span class="muted">{e.startsAt}</span>
						<span class="badge">{e.phase}</span>
					</li>
				{:else}
					<li class="muted">Zatím žádný event.</li>
				{/each}
			</ul>
		</div>
		<div class="card">
			<h2>Nový event</h2>
			<label for="cfg">Konfigurace hry (JSON, nepovinné)</label>
			<input id="cfg" type="file" accept=".json,application/json" onchange={pickConfig} />
			<p class="muted">
				{configInfo || 'Bez souboru dostane event neutrální výchozí frakce a krycí jména; příběh a mise jdou nahrát i později. Formát: docs/KONFIGURACE.md.'}
			</p>
			<label for="mode">Hra</label>
			<select id="mode" bind:value={mode}>
				<option value="traitors">Zrádci (dvě strany, soudy a vraždy)</option>
				<option value="factions">Frakce (Operace Jmelí: role, mise, dukáty)</option>
			</select>
			<label for="n">Název</label>
			<input id="n" bind:value={name} />
			<div class="row">
				<div class="grow">
					<label for="d">Termín</label>
					<input id="d" type="date" bind:value={startsAt} />
				</div>
				<div class="grow">
					<label for="l">Výchozí jazyk</label>
					<select id="l" bind:value={lang}>
						<option value="cs">čeština</option>
						<option value="en">English</option>
					</select>
				</div>
				<div class="grow">
					<label for="m">Min. hráčů ve frakci</label>
					<input id="m" type="number" min="1" bind:value={minFactionSize} />
				</div>
			</div>
			<button style="margin-top: 12px" disabled={!name.trim()} onclick={create}>Vytvořit event</button>
			{#if error}<p class="error">{error}</p>{/if}
		</div>
	{/if}
</main>
