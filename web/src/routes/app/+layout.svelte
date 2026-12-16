<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { tr } from '$lib/traitors.svelte';
	import { connectLive, emitTopic } from '$lib/live';
	import { session, clockState, refreshMe, startClock } from '$lib/session.svelte';
	import { t, countdown, actName } from '$lib/i18n.svelte';
	import { registerSW } from '$lib/push';

	let { children } = $props();

	onMount(() => {
		refreshMe();
		registerSW();
		const stopClock = startClock();
		const stopLive = connectLive((topic) => {
			if (topic === 'me' || topic === 'event' || topic === 'reconnect' || topic === 'money') refreshMe();
			emitTopic(topic);
		});
		return () => {
			stopClock();
			stopLive();
		};
	});

	const phase = $derived(session.event?.phase ?? 'setup');
	const inGame = $derived(phase === 'game' || phase === 'ended');
	const paralyzedLeft = $derived(session.me ? session.me.paralyzedUntil - clockState.now : 0);

	const traitors = $derived(session.event?.mode === 'traitors');
	// The traitors mode has its own pages; old links (and scanned QR codes) are sent there.
	$effect(() => {
		const path = page.url.pathname;
		if (traitors && !path.startsWith('/app/t')) {
			goto(path === '/app/actions' ? '/app/t/actions' + page.url.search : '/app/t', { replaceState: true });
		}
	});
	const trTabs = $derived([
		{ href: '/app/t', label: t('tr.nav.game'), show: true },
		{ href: '/app/t/board', label: t('tr.nav.board'), show: true },
		{ href: '/app/t/dm', label: t('tr.nav.dm'), show: true },
		{ href: '/app/t/actions', label: t('tr.nav.actions'), show: true }
	]);

	const tabs = $derived(traitors ? trTabs : [
		{ href: '/app', label: t('nav.dossier'), show: true },
		{ href: '/app/selection', label: t('nav.selection'), show: !inGame },
		{ href: '/app/actions', label: t('nav.actions'), show: inGame },
		{ href: '/app/missions', label: t('nav.missions'), show: inGame },
		{ href: '/app/public', label: t('nav.public'), show: true },
		{ href: '/app/faction', label: t('nav.faction'), show: inGame },
		{ href: '/app/money', label: t('nav.money'), show: inGame }
	]);
</script>

{#if !session.loaded}
	<main class="page"><p class="muted">{t('common.loading')}</p></main>
{:else if !session.me}
	<main class="page">
		<div class="card" style="margin-top: 20vh; text-align: center">
			<p><span class="stamp">Access denied</span></p>
			<p>{t('err.not_logged_in')}</p>
		</div>
	</main>
{:else}
	<header class="top">
		<span class="title">{session.event?.name || t('app.title')}</span>
		<span class="phase">
			{#if traitors && tr.state?.phase}
				{t('tr.header', { round: tr.state.round, rounds: tr.state.rounds, phase: t('tr.phase.' + tr.state.phase) })}
			{:else if phase === 'game' && session.event?.act}
				{t('act.header', { n: session.event.act, name: actName(session.event.acts, session.event.act) })}
			{:else}
				{t('phase.' + phase)}
			{/if}
		</span>
	</header>

	{@render children()}

	{#if paralyzedLeft > 0}
		<div class="paralyzed" role="alertdialog">
			<div>
				<p><span class="stamp">Paralyzed</span></p>
				<p>{t('dossier.paralyzed', { time: countdown(paralyzedLeft) })}</p>
			</div>
		</div>
	{/if}

	<nav class="tabs">
		{#each tabs.filter((x) => x.show) as tab (tab.href)}
			<a href={tab.href} class:active={page.url.pathname === tab.href}>{tab.label}</a>
		{/each}
	</nav>
{/if}

<style>
	.top {
		position: sticky;
		top: 0;
		z-index: 5;
		display: flex;
		justify-content: space-between;
		align-items: center;
		padding: calc(10px + env(safe-area-inset-top)) 16px 10px;
		background: rgba(13, 17, 23, 0.92);
		backdrop-filter: blur(6px);
		border-bottom: 1px solid var(--line);
	}
	.title {
		font-weight: 700;
		color: var(--gold);
		letter-spacing: 0.04em;
	}
	.phase {
		font-size: 0.8rem;
		color: var(--muted);
	}
	.tabs {
		position: fixed;
		bottom: 0;
		left: 0;
		right: 0;
		display: flex;
		background: var(--panel);
		border-top: 1px solid var(--line);
		padding-bottom: env(safe-area-inset-bottom);
		z-index: 5;
	}
	.tabs a {
		flex: 1;
		text-align: center;
		padding: 14px 2px;
		color: var(--muted);
		text-decoration: none;
		font-size: 0.78rem;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		min-width: 0;
	}
	.tabs a.active {
		color: var(--gold);
		font-weight: 600;
	}
	.paralyzed {
		position: fixed;
		inset: 0;
		z-index: 20;
		background: rgba(10, 10, 12, 0.94);
		display: grid;
		place-items: center;
		text-align: center;
		padding: 24px;
		font-size: 1.1rem;
	}
</style>
