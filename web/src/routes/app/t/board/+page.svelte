<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock } from '$lib/session.svelte';
	import { t, errText } from '$lib/i18n.svelte';
	import PublicFeed, { type PublicMessage } from '$lib/PublicFeed.svelte';

	let messages = $state<PublicMessage[]>([]);
	let body = $state('');
	let signature = $state<'anon' | 'agent'>('agent');
	let error = $state('');
	let sending = $state(false);

	async function load() {
		const d = await api<{ messages: PublicMessage[]; now: number }>('/public');
		syncClock(d.now);
		messages = d.messages;
	}

	onMount(() => {
		load();
		return onTopic((topic) => {
			if (topic === 'public' || topic === 'reconnect') load();
		});
	});

	async function send() {
		error = '';
		sending = true;
		try {
			await api('/public', { body, signature, delay: 0 });
			body = '';
			await load();
		} catch (e) {
			error = errText(e);
		} finally {
			sending = false;
		}
	}

	const me = $derived(session.me as any);
	const canPost = $derived(session.event?.phase === 'game' && me?.alive !== false && (me?.paralyzedUntil ?? 0) <= clockState.now);
</script>

<main class="page">
	<h1>{t('pub.title')}</h1>
	<p class="help">ℹ️ {t('tr.help.board')}</p>
	{#if canPost}
		<div class="card">
			<textarea bind:value={body} maxlength="500" placeholder={t('tr.board.placeholder')}></textarea>
			<div class="row" style="margin-top: 10px">
				<select class="grow" bind:value={signature} aria-label={t('tr.board.as')}>
					<option value="agent">{me?.agentName}</option>
					<option value="anon">{t('tr.board.anon')}</option>
				</select>
				<button disabled={!body.trim() || sending} onclick={send}>{t('tr.board.send')}</button>
			</div>
			{#if error}<p class="error">{error}</p>{/if}
		</div>
	{:else}
		<p class="muted">{t('tr.readonly')}</p>
	{/if}
	<div class="card">
		<PublicFeed {messages} factions={[]} now={clockState.now} />
	</div>
</main>
