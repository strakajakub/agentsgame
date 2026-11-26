<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { t, ui, errText, type FactionInfo } from '$lib/i18n.svelte';
	import PublicFeed, { type PublicMessage } from '$lib/PublicFeed.svelte';

	const id = Number(page.params.id);
	let name = $state('');
	let phase = $state('');
	let factions = $state<FactionInfo[]>([]);
	let messages = $state<PublicMessage[]>([]);
	let now = $state(0);
	let body = $state('');
	let info = $state('');
	let error = $state('');

	async function load() {
		const d = await api<{ event: { name: string; phase: string; lang: 'cs' | 'en' }; factions: FactionInfo[]; messages: PublicMessage[]; now: number }>(
			`/events/${id}/public`
		);
		name = d.event.name;
		phase = d.event.phase;
		factions = d.factions;
		messages = d.messages;
		now = d.now;
		if (!info) ui.lang = d.event.lang;
	}

	onMount(() => {
		load();
		return connectLive(() => load(), id);
	});

	async function send() {
		error = info = '';
		try {
			await api(`/events/${id}/public`, { body });
			body = '';
			info = t('pub.guestSent');
		} catch (e) {
			error = errText(e);
		}
	}
</script>

<main class="page">
	<h1>{name} · {t('pub.title')}</h1>
	{#if phase === 'selection' || phase === 'game'}
		<div class="card">
			<textarea bind:value={body} maxlength="300" placeholder={t('pub.placeholder')}></textarea>
			<p class="muted">{t('pub.guestNote')}</p>
			<button disabled={!body.trim()} onclick={send}>{t('pub.send')}</button>
			{#if info}<p class="success">{info}</p>{/if}
			{#if error}<p class="error">{error}</p>{/if}
		</div>
	{/if}
	<div class="card">
		<PublicFeed {messages} {factions} {now} />
	</div>
</main>
