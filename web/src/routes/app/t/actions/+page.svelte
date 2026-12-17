<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, refreshMe } from '$lib/session.svelte';
	import { t, errText, countdown } from '$lib/i18n.svelte';
	import { clockState } from '$lib/session.svelte';
	import { tr, loadTr } from '$lib/traitors.svelte';
	import QrScanner from '$lib/QrScanner.svelte';
	import QRCode from 'qrcode';

	let ab = $state<any>(null);
	let scanning = $state(false);
	let info = $state('');
	let error = $state('');
	let stickerCode = $state(''); // an armed sticker waiting for "was it on you?"
	let seduceWho = $state('');
	let seducedWho = $state('');
	let healWho = $state('');
	let shieldWho = $state('');

	const me = $derived(session.me as any);
	const roles = $derived((me?.roles ?? []).map((r: any) => r.role) as string[]);
	const others = $derived((tr.state?.alive ?? []).filter((p) => p.id !== me?.id));
	const active = $derived(session.event?.phase === 'game' && me?.alive !== false);

	async function load() {
		ab = await api('/abilities');
	}

	onMount(() => {
		load();
		const code = page.url.searchParams.get('code');
		if (code) handleCode(code);
		return onTopic((topic) => {
			if (topic === 'ability' || topic === 'me' || topic === 'reconnect') load();
		});
	});

	async function run(fn: () => Promise<void>) {
		error = '';
		info = '';
		try {
			await fn();
		} catch (e) {
			error = errText(e);
		}
	}

	// Showing identity: a short-lived QR another player scans with his scanner.
	let showQr = $state('');
	let showUntil = $state(0);
	let showAs = $state('');
	const idn = $derived(tr.state?.identity);
	function showIdentity() {
		run(async () => {
			const r = await api<{ code: string; expiresAt: number }>('/t/show', showAs ? { ak: showAs } : {});
			showQr = await QRCode.toDataURL(`${location.origin}/q/${r.code}`, { margin: 2, width: 520 });
			showUntil = r.expiresAt;
			armed = false;
			loadTr();
		});
	}
	// The code works once: as soon as somebody scans it (or it expires) the QR disappears.
	let armed = $state(false);
	$effect(() => {
		if (!showQr) return;
		if (idn?.codeActive) armed = true;
		else if (armed || showUntil <= clockState.now) showQr = '';
	});
	function hideIdentity() {
		showQr = '';
		api('/t/show', undefined, 'DELETE').catch(() => {});
	}

	function handleCode(raw: string) {
		scanning = false;
		run(async () => {
			const r = await api<any>('/scan', { code: raw });
			if (r.kind === 'chain') info = t('tr.act.chain');
			else if (r.kind === 'puzzle') info = t('tr.act.puzzle', { which: r.which });
			else if (r.kind === 'sticker') {
				if (r.state === 'armed') stickerCode = r.code;
				else info = t('tr.act.' + (['claimed', 'own', 'used'].includes(r.state) ? r.state : 'inactive'));
			} else if (r.kind === 'identity') info = t('tr.show.saw', { name: r.realName, agent: r.agentName });
			else info = t('tr.act.unknown');
			load();
			loadTr();
		});
	}

	function resolveSticker(onMe: boolean) {
		const code = stickerCode;
		stickerCode = '';
		if (!onMe) return;
		run(async () => {
			const r = await api<any>('/sticker/resolve', { code, onMe: true });
			info = r.state === 'paralyzed' ? t('tr.act.paralyzed') : t('tr.act.inactive');
			refreshMe();
		});
	}

	const seduce = (path: string, who: string) =>
		run(async () => {
			const r = await api<any>(path, { playerId: Number(who) });
			info = t(r.matched ? 'tr.act.matched' : 'tr.act.wait');
			seduceWho = seducedWho = '';
			load();
		});

	const heal = () =>
		run(async () => {
			const r = await api<any>('/heal', { playerId: Number(healWho) });
			info = t(r.healed ? 'tr.act.healed' : 'tr.act.notParalyzed');
			healWho = '';
			load();
		});

	const shield = () =>
		run(async () => {
			await api('/t/shield', { playerId: Number(shieldWho) });
			info = t('tr.act.shieldDone');
			shieldWho = '';
			loadTr();
		});
</script>

{#snippet picker(value: string, set: (v: string) => void)}
	<select class="grow" {value} onchange={(e) => set((e.currentTarget as HTMLSelectElement).value)}>
		<option value="">{t('tr.act.who')}</option>
		{#each others as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
	</select>
{/snippet}

<main class="page">
	<h1>{t('tr.nav.actions')}</h1>
	<p class="help">ℹ️ {t('tr.help.actions')}</p>
	{#if info}<p class="success">{info}</p>{/if}
	{#if error}<p class="error">{error}</p>{/if}

	{#if !active}
		<p class="muted">{t('tr.readonly')}</p>
	{:else}
		<div class="card">
			<h2>{t('tr.act.scanner')}</h2>
			<p class="help">ℹ️ {t('tr.help.scanner')}</p>
			{#if scanning}
				<QrScanner onCode={handleCode} onClose={() => (scanning = false)} />
			{:else}
				<button onclick={() => ((scanning = true), (info = ''), (error = ''))}>{t('tr.act.scan')}</button>
			{/if}
			{#if stickerCode}
				<p><b>{t('tr.act.stickerOn')}</b></p>
				<div class="row">
					<button class="danger" onclick={() => resolveSticker(true)}>{t('tr.act.onMe')}</button>
					<button class="ghost" onclick={() => resolveSticker(false)}>{t('tr.act.notMe')}</button>
				</div>
			{/if}
		</div>

		<div class="card">
			<h2>{t('tr.show.title')}</h2>
			<p class="help">ℹ️ {t('tr.show.help', { percent: idn?.percent ?? 50 })}</p>
			<p class="help">⚠️ {t('tr.show.risk')}</p>
			{#if showQr}
				<img class="showqr" src={showQr} alt="QR" />
				<p class="muted">{t('tr.show.valid', { time: countdown(showUntil - clockState.now) })}</p>
				<button class="ghost" onclick={hideIdentity}>{t('tr.show.hide')}</button>
			{:else}
				{#if me?.side === 'traitor'}
					<p class="help">🗡 {t('tr.show.lie')}</p>
					<select bind:value={showAs}>
						<option value="">{t('tr.show.asMe', { agent: me.agentName })}</option>
						{#each (tr.state?.agents ?? []).filter((a) => a.alive && a.agentName !== me.agentName) as a (a.ak)}
							<option value={a.ak}>{t('tr.show.as', { agent: a.agentName })}</option>
						{/each}
					</select>
				{/if}
				<button onclick={showIdentity}>{t('tr.show.button')}</button>
			{/if}
			{#if idn}
				<p class={idn.verified ? 'success' : 'muted'}>
					{idn.verified ? '✅ ' + t('tr.show.verified') : t('tr.show.progress', { n: idn.seenBy, needed: idn.needed })}
				</p>
				{#if idn.seen.length}
					<h2>{t('tr.show.seen')}</h2>
					<ul class="list">
						{#each idn.seen as x (x.agentName)}<li class:gone={!x.alive}><b>{x.realName}</b> = {x.agentName}</li>{/each}
					</ul>
				{/if}
			{/if}
		</div>

		{#if roles.includes('assassin') && ab?.assassin}
			<div class="card">
				<p>{t('tr.role.assassin')}</p>
				<p><b>{t('tr.act.stickers', { n: ab.assassin.stickers.length })}</b></p>
			</div>
		{/if}

		{#if roles.includes('seducer')}
			<div class="card">
				<p>{t('tr.role.seducer')}</p>
				<div class="row">
					{@render picker(seduceWho, (v) => (seduceWho = v))}
					<button disabled={!seduceWho} onclick={() => seduce('/seduce', seduceWho)}>{t('tr.act.seduce')}</button>
				</div>
				{#if ab?.seducer?.pending}
					<p class="muted">{ab.seducer.pending.realName}: {countdown(ab.seducer.pending.expiresAt - clockState.now)}</p>
				{/if}
				{#if ab?.seducer?.results?.length}
					<h3>{t('tr.act.seducedList')}</h3>
					<ul class="list">
						{#each ab.seducer.results as r (r.realName)}<li><b>{r.realName}</b> = {r.agentName}</li>{/each}
					</ul>
				{/if}
			</div>
		{/if}

		{#if roles.includes('medic')}
			<div class="card">
				<p>{t('tr.role.medic')}</p>
				<div class="row">
					{@render picker(healWho, (v) => (healWho = v))}
					<button disabled={!healWho} onclick={heal}>{t('tr.act.heal')}</button>
				</div>
				{#if tr.state?.shieldUsed}
					<p class="muted">{t('tr.act.shieldUsed')}</p>
				{:else}
					<div class="row" style="margin-top: 10px">
						{@render picker(shieldWho, (v) => (shieldWho = v))}
						<button disabled={!shieldWho} onclick={shield}>{t('tr.act.shield')}</button>
					</div>
				{/if}
			</div>
		{/if}

		<div class="card">
			<h2>{t('tr.act.seduced')}</h2>
			<p class="muted">{t('tr.act.seducedHint')}</p>
			<div class="row">
				{@render picker(seducedWho, (v) => (seducedWho = v))}
				<button class="ghost" disabled={!seducedWho} onclick={() => seduce('/seduced', seducedWho)}>{t('tr.act.record')}</button>
			</div>
			{#if ab?.seducedBy?.length}
				<p>{t('tr.act.seducedBy')}: <b>{ab.seducedBy.map((x: any) => x.realName).join(', ')}</b></p>
			{/if}
		</div>
	{/if}
</main>

<style>
	.showqr {
		display: block;
		width: 100%;
		max-width: 320px;
		margin: 10px auto;
		border-radius: 8px;
	}
	.gone {
		opacity: 0.5;
		text-decoration: line-through;
	}
</style>
