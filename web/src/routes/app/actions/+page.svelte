<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock, refreshMe, factionById } from '$lib/session.svelte';
	import { t, factionName, countdown, clock, errText } from '$lib/i18n.svelte';
	import QrScanner from '$lib/QrScanner.svelte';

	interface Abilities {
		roles: { role: string }[] | null;
		now: number;
		accuse: { bonus: number; penalty: number };
		assassin?: { stickers: { code: string; status: string; usedAt: number }[]; freeLeft: number; price: number };
		seducer?: {
			pending?: { realName: string; expiresAt: number };
			results: { realName: string; agentName: string; factionId: number; at: number }[];
		};
		seducedBy: { realName: string; at: number }[];
		seducedPending?: { realName: string; expiresAt: number };
	}

	let ab = $state<Abilities | null>(null);
	let players = $state<{ id: number; realName: string; convictedAssassin: boolean }[]>([]);
	let scanning = $state(false);
	let armedCode = $state('');
	let scanMsg = $state('');
	let error = $state('');

	let seduceTarget = $state(0);
	let seducedBy = $state(0);
	let accused = $state(0);
	let sedMsg = $state('');
	let vicMsg = $state('');
	let accMsg = $state('');

	async function load() {
		const d = await api<Abilities>('/abilities');
		syncClock(d.now);
		ab = d;
		players = (await api<{ players: typeof players }>('/players')).players;
	}

	onMount(() => {
		load();
		const code = page.url.searchParams.get('code');
		if (code) {
			goto('/app/actions', { replaceState: true });
			handleCode(code);
		}
		return onTopic((topic) => {
			if (['ability', 'me', 'money', 'reconnect'].includes(topic)) load();
		});
	});

	async function handleCode(raw: string) {
		scanning = false;
		scanMsg = error = '';
		armedCode = '';
		try {
			const r = await api<{ kind: string; state?: string; code?: string; cost?: number }>('/scan', { code: raw });
			if (r.kind !== 'sticker') {
				scanMsg = t('scan.unknown');
				return;
			}
			switch (r.state) {
				case 'claimed':
					scanMsg = r.cost ? t('sticker.claimedPaid', { cost: r.cost }) : t('sticker.claimed');
					load();
					break;
				case 'armed':
					armedCode = r.code!;
					break;
				case 'own':
					scanMsg = t('sticker.own');
					break;
				case 'used':
					scanMsg = t('sticker.used');
					break;
				default:
					scanMsg = t('sticker.inactive');
			}
		} catch (e) {
			error = errText(e);
		}
	}

	async function resolveSticker(onMe: boolean) {
		error = '';
		try {
			const r = await api<{ state: string; bonus?: number }>('/sticker/resolve', { code: armedCode, onMe });
			armedCode = '';
			if (r.state === 'reported') scanMsg = r.bonus ? t('sticker.reportedBonus', { n: r.bonus }) : t('sticker.reported');
			else if (r.state === 'paralyzed') scanMsg = t('sticker.paralyzed');
			else scanMsg = t('sticker.immune');
			refreshMe();
		} catch (e) {
			armedCode = '';
			error = errText(e);
		}
	}

	async function seduce() {
		sedMsg = error = '';
		try {
			const r = await api<{ matched: boolean }>('/seduce', { playerId: Number(seduceTarget) });
			if (r.matched) sedMsg = t('sed.matched');
			await load();
		} catch (e) {
			error = errText(e);
		}
	}

	async function seducedMe() {
		vicMsg = error = '';
		try {
			await api('/seduced', { playerId: Number(seducedBy) });
			await load();
		} catch (e) {
			error = errText(e);
		}
	}

	async function accuse() {
		accMsg = error = '';
		try {
			const r = await api<{ correct: boolean; bonus?: number; penalty?: number; voided?: number }>('/accuse', {
				playerId: Number(accused)
			});
			if (r.correct) accMsg = r.bonus ? t('acc.correct', { n: r.bonus, v: r.voided ?? 0 }) : t('acc.correctNoBonus');
			else accMsg = t('acc.wrong', { n: r.penalty ?? 0 });
			accused = 0;
			await load();
			refreshMe();
		} catch (e) {
			error = errText(e);
		}
	}

	const inGame = $derived(session.event?.phase === 'game');
	const left = (until?: number) => (until ? until - clockState.now : 0);
</script>

<main class="page">
	{#if !inGame}
		<div class="card"><p>{t('fac.waiting')}</p></div>
	{:else if ab}
		<!-- Scanner -->
		<div class="card">
			<h2>{t('scan.title')}</h2>
			{#if scanning}
				<QrScanner onCode={handleCode} onClose={() => (scanning = false)} />
			{:else}
				<button onclick={() => (scanning = true)}>{t('scan.open')}</button>
			{/if}
			{#if armedCode}
				<div class="alert">
					<p><strong>{t('sticker.armedQ')}</strong></p>
					<div class="row">
						<button class="danger" onclick={() => resolveSticker(true)}>{t('sticker.onMe')}</button>
						<button onclick={() => resolveSticker(false)}>{t('sticker.onOther')}</button>
					</div>
					<p class="muted">{t('sticker.onMeNote')}</p>
				</div>
			{/if}
			{#if scanMsg}<p class="success">{scanMsg}</p>{/if}
		</div>

		{#if error}<p class="error">{error}</p>{/if}

		<!-- Assassin -->
		{#if ab.assassin}
			<div class="card">
				<h2>{t('asn.title')}</h2>
				<p class="muted">{t('asn.howto')}</p>
				<p>{t('asn.free', { n: ab.assassin.freeLeft, price: ab.assassin.price })}</p>
				<h3>{t('asn.stickers')}</h3>
				<ul class="list">
					{#each ab.assassin.stickers as s (s.code)}
						<li class="row">
							<span class="mono grow">{s.code}</span>
							<span class="badge" class:gold={s.status === 'armed'} class:red={s.status === 'used'}>{t('asn.status.' + s.status)}</span>
							{#if s.usedAt}<span class="muted">{clock(s.usedAt)}</span>{/if}
						</li>
					{:else}
						<li class="muted">{t('asn.none')}</li>
					{/each}
				</ul>
			</div>
		{/if}

		<!-- Seducer -->
		{#if ab.seducer}
			<div class="card">
				<h2>{t('sed.title')}</h2>
				<p class="muted">{t('sed.text')}</p>
				<label for="st">{t('sed.who')}</label>
				<select id="st" bind:value={seduceTarget}>
					<option value={0}>—</option>
					{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
				</select>
				<button style="margin-top: 10px" disabled={!seduceTarget} onclick={seduce}>{t('sed.go')}</button>
				{#if ab.seducer.pending && left(ab.seducer.pending.expiresAt) > 0}
					<p class="muted">{t('sed.pending', { name: ab.seducer.pending.realName, time: countdown(left(ab.seducer.pending.expiresAt)) })}</p>
				{/if}
				{#if sedMsg}<p class="success">{sedMsg}</p>{/if}
				{#if ab.seducer.results.length}
					<h3 style="margin-top: 14px">{t('sed.results')}</h3>
					<ul class="list">
						{#each ab.seducer.results as r (r.at + r.realName)}
							<li>
								{t('sed.result', { name: r.realName, agent: r.agentName, faction: factionName(factionById(r.factionId)) })}
								<span class="muted"> · {clock(r.at)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/if}

		<!-- Everybody: seduced -->
		<div class="card">
			<h2>{t('vic.title')}</h2>
			<p class="muted">{t('vic.text')}</p>
			<label for="sb">{t('vic.who')}</label>
			<select id="sb" bind:value={seducedBy}>
				<option value={0}>—</option>
				{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
			</select>
			<button style="margin-top: 10px" disabled={!seducedBy} onclick={seducedMe}>{t('vic.go')}</button>
			{#if ab.seducedPending && left(ab.seducedPending.expiresAt) > 0}
				<p class="muted">{t('vic.pending', { name: ab.seducedPending.realName, time: countdown(left(ab.seducedPending.expiresAt)) })}</p>
			{/if}
			{#if vicMsg}<p class="success">{vicMsg}</p>{/if}
			{#each ab.seducedBy as s (s.at + s.realName)}
				<p class="warn">{t('vic.by', { name: s.realName })} <span class="muted">· {clock(s.at)}</span></p>
			{/each}
		</div>

		<!-- Everybody: catch an assassin -->
		<div class="card">
			<h2>{t('acc.title')}</h2>
			<p class="muted">{t('acc.text', { bonus: ab.accuse.bonus, penalty: ab.accuse.penalty })}</p>
			<label for="ac">{t('acc.who')}</label>
			<select id="ac" bind:value={accused}>
				<option value={0}>—</option>
				{#each players as p (p.id)}
					<option value={p.id}>{p.realName}{p.convictedAssassin ? ` (${t('acc.convicted')})` : ''}</option>
				{/each}
			</select>
			<button style="margin-top: 10px" disabled={!accused} onclick={accuse}>{t('acc.go')}</button>
			{#if accMsg}<p class="success">{accMsg}</p>{/if}
			{#if players.some((p) => p.convictedAssassin)}
				<h3 style="margin-top: 14px">{t('acc.convictedList')}</h3>
				<ul class="list">
					{#each players.filter((p) => p.convictedAssassin) as p (p.id)}
						<li>☠ {p.realName}</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}
</main>

<style>
	.alert {
		margin-top: 14px;
		padding: 12px;
		border: 2px solid var(--red);
		border-radius: var(--radius);
	}
	.warn {
		color: #ffb4a8;
	}
</style>
