<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock } from '$lib/session.svelte';
	import { t, factionName, errText, type FactionInfo } from '$lib/i18n.svelte';
	import PublicFeed, { type PublicMessage } from '$lib/PublicFeed.svelte';

	let messages = $state<PublicMessage[]>([]);
	let myFactions = $state<FactionInfo[]>([]);
	let body = $state('');
	let signature = $state<'anon' | 'agent' | 'faction' | 'chief'>('anon');
	let sigFaction = $state(0);
	let delay = $state(-1);
	let error = $state('');
	let sending = $state(false);

	async function load() {
		const d = await api<{ messages: PublicMessage[]; now: number }>('/public');
		syncClock(d.now);
		messages = d.messages;
	}

	async function loadFactions() {
		const d = await api<{ factions: FactionInfo[] }>('/faction');
		myFactions = d.factions;
		if (!sigFaction && myFactions.length) sigFaction = myFactions[0].id;
	}

	onMount(() => {
		load();
		loadFactions();
		const tick = setInterval(() => {
			if (messages.some((m) => m.pending && m.at <= clockState.now)) load();
		}, 3000);
		const off = onTopic((topic) => {
			if (topic === 'public' || topic === 'reconnect') load();
			if (topic === 'event' || topic === 'me') loadFactions();
		});
		return () => {
			clearInterval(tick);
			off();
		};
	});

	async function send() {
		error = '';
		sending = true;
		try {
			await api('/public', { body, signature, factionId: sigFaction, delay });
			body = '';
			await load();
		} catch (e) {
			error = errText(e);
		} finally {
			sending = false;
		}
	}

	const canPost = $derived(session.event?.phase === 'selection' || session.event?.phase === 'game');
	// The gossip may sign on behalf of any regular faction during the game.
	const isGossip = $derived(session.event?.phase === 'game' && !!session.me?.roles?.some((r) => r.role === 'gossip'));
	const signFactions = $derived(isGossip ? session.factions.filter((f) => !f.independent) : myFactions);
	$effect(() => {
		if (signFactions.length && !signFactions.some((f) => f.id === sigFaction)) sigFaction = signFactions[0].id;
	});
</script>

<main class="page">
	<h1>{t('pub.title')}</h1>

	{#if canPost}
		<div class="card">
			<textarea bind:value={body} maxlength="500" placeholder={t('pub.placeholder')}></textarea>
			<div class="row">
				<div class="grow">
					<label for="sig">{t('pub.signature')}</label>
					<select id="sig" bind:value={signature}>
						<option value="anon">{t('pub.sig.anon')}</option>
						<option value="agent">{t('pub.sig.agent')} ({session.me?.agentName})</option>
						{#if signFactions.length}<option value="faction">{t('pub.sig.faction')}</option>{/if}
						{#if session.me?.isChief}<option value="chief">{t('pub.sig.chief')}</option>{/if}
					</select>
				</div>
				<div class="grow">
					<label for="delay">{t('pub.delay')}</label>
					<select id="delay" bind:value={delay}>
						<option value={-1}>{t('pub.delay.random')}</option>
						<option value={0}>{t('pub.delay.now')}</option>
						{#each [1, 3, 5, 10, 15] as n (n)}
							<option value={n * 60}>{t('pub.delay.min', { n })}</option>
						{/each}
					</select>
				</div>
			</div>
			{#if signature === 'faction'}
				<label for="sigf">{t('pub.sig.faction')}</label>
				<select id="sigf" bind:value={sigFaction}>
					{#each signFactions as f (f.id)}
						<option value={f.id}>{factionName(f)}</option>
					{/each}
				</select>
				{#if isGossip}<p class="muted">{t('pub.gossipNote')}</p>{/if}
			{/if}
			<button style="margin-top: 12px" disabled={!body.trim() || sending} onclick={send}>{t('pub.send')}</button>
			{#if error}<p class="error">{error}</p>{/if}
		</div>
	{/if}

	<div class="card">
		<PublicFeed {messages} factions={session.factions} now={clockState.now} />
	</div>
</main>
