<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { t, ui, factionName, countdown, type FactionInfo } from '$lib/i18n.svelte';
	import PublicFeed, { type PublicMessage } from '$lib/PublicFeed.svelte';

	interface Screen {
		event: { id: number; name: string; phase: string; lang: 'cs' | 'en'; selectionDeadline: number; act: number; actName: string };
		factions: FactionInfo[];
		messages: PublicMessage[];
		now: number;
		selection?: { votes: number; total: number; needed: number; counts: Record<number, number>; factionsOk: boolean };
		scores?: { factionId: number; total: number }[];
		traitors?: any;
	}
	const trPhase: Record<string, string> = { task: 'tr.phase.task', reward: 'tr.phase.reward', oracle: 'tr.phase.oracle', trial: 'tr.phase.trial', night: 'tr.phase.night', ended: 'tr.phase.ended' };

	const id = Number(page.params.id);
	let s = $state<Screen | null>(null);
	let now = $state(0);

	async function load() {
		s = await api<Screen>(`/events/${id}/screen`);
		now = s.now;
		ui.lang = s.event.lang;
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const tick = setInterval(() => (now += 1), 1000);
		return () => {
			stop();
			clearInterval(tick);
		};
	});

	const maxScore = $derived(Math.max(1, ...(s?.scores ?? []).map((x) => x.total)));
</script>

<main class="screen">
	{#if s}
		<header>
			<h1>{s.event.name}</h1>
			<span class="phase">
				{#if s.traitors?.phase}
					{t('tr.header', { round: s.traitors.round, rounds: s.traitors.rounds, phase: t(trPhase[s.traitors.phase]) })}
				{:else}
					{t('phase.' + s.event.phase)}{#if s.event.phase === 'game' && s.event.act} · {s.event.act}. {s.event.actName}{/if}
				{/if}
			</span>
		</header>
		<div class="grid">
			<section class="feed">
				<h2>{t('pub.title')}</h2>
				<PublicFeed messages={s.messages} factions={s.factions} {now} big />
			</section>
			<aside>
				{#if s.selection}
					<h2>{t('phase.selection')}</h2>
					<p class="huge">{t('sel.votes', { n: s.selection.votes, total: s.selection.total })}</p>
					{#if s.event.selectionDeadline}
						<p class="huge gold">{countdown(s.event.selectionDeadline - now)}</p>
					{/if}
					<ul class="list">
						{#each s.factions as f (f.id)}
							<li class="row"><span class="grow">{factionName(f)}</span><strong>{s.selection.counts[f.id] ?? 0}</strong></li>
						{/each}
					</ul>
				{/if}
				{#if s.traitors?.phase}
					{@const x = s.traitors}
					{#if x.phase === 'ended'}
						<p class="huge gold">{t(x.winner === 'faithful' ? 'tr.won.faithful' : 'tr.won.traitors')}</p>
						<p>{t('tr.traitorsWere')}: {x.traitors.map((p: any) => `${p.realName} (${p.agentName})`).join(', ')}</p>
					{:else}
						{@const left = x.phaseStartedAt + x.phaseSeconds - now}
						<p class="huge gold">{left > 0 ? countdown(left) : '0:00'}</p>
						{#each x.polls as p (p.kind)}
							<p>{t(p.kind === 'trial' && p.runoff ? 'tr.poll.trialRunoff' : 'tr.poll.' + p.kind)}<br /><b>{t('tr.poll.count', { votes: p.votes, voters: p.voters })}</b></p>
						{/each}
						{#if x.leaks.length}<p>🔎 {t('tr.leaks')} <b>{x.leaks.join(', ')}</b></p>{/if}
					{/if}
					<h2>{t('tr.alive', { n: x.alive.length })}</h2>
					<p class="names">{x.alive.join(' · ')}</p>
					{#if x.dead.length}
						<h2>{t('tr.dead', { n: x.dead.length })}</h2>
						<ul class="list names">
							{#each x.dead as d (d.id)}
								<li>⬛ {d.realName} = {d.agentName}{d.side ? ` · ${t(d.side === 'traitor' ? 'tr.wasTraitor' : 'tr.wasFaithful')}` : ''}</li>
							{/each}
						</ul>
					{/if}
				{:else if s.scores}
					<h2>{t('fac.treasury')}</h2>
					{#each s.scores as sc (sc.factionId)}
						<div class="score">
							<div class="row"><span class="grow">{factionName(s.factions.find((f) => f.id === sc.factionId))}</span><strong>{sc.total}</strong></div>
							<div class="bar"><div style={`width: ${(sc.total / maxScore) * 100}%`}></div></div>
						</div>
					{/each}
				{/if}
			</aside>
		</div>
	{/if}
</main>

<style>
	.screen {
		padding: 24px 32px;
		min-height: 100vh;
	}
	header {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		border-bottom: 2px solid var(--gold);
		margin-bottom: 20px;
	}
	header h1 {
		font-size: 2.4rem;
		color: var(--gold);
	}
	.phase {
		font-size: 1.3rem;
		color: var(--muted);
	}
	.grid {
		display: grid;
		grid-template-columns: 2fr 1fr;
		gap: 32px;
	}
	.feed {
		max-height: calc(100vh - 140px);
		overflow: hidden;
	}
	aside {
		font-size: 1.3rem;
	}
	.huge {
		font-size: 2rem;
		font-weight: 700;
	}
	.gold {
		color: var(--gold);
	}
	.score {
		margin: 14px 0;
	}
	.names {
		font-size: 1.05rem;
	}
	.bar {
		height: 12px;
		background: var(--panel-2);
		border-radius: 6px;
		overflow: hidden;
	}
	.bar div {
		height: 100%;
		background: var(--gold);
	}
</style>
