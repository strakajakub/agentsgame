<script lang="ts">
	// Private messages between agents. For traitors the list starts with their secret board;
	// it lives here (and not in its own tab) so that every phone shows the same navigation.
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState } from '$lib/session.svelte';
	import { t, errText, clock } from '$lib/i18n.svelte';
	import { tr, loadTr } from '$lib/traitors.svelte';
	import TrPoll from '$lib/TrPoll.svelte';

	interface Thread {
		ak: string;
		agentName: string;
		alive: boolean;
		last: string;
		at: number;
		mine: boolean;
	}
	interface Msg {
		as?: string;
		body: string;
		at: number;
		mine: boolean;
		system?: boolean;
		agentName?: string;
		realName?: string;
	}

	let threads = $state<Thread[]>([]);
	let open = $state(''); // agent key, or '*' for the traitors' board
	let openName = $state('');
	let openAlive = $state(true);
	let msgs = $state<Msg[]>([]);
	let body = $state('');
	let pick = $state('');
	let error = $state('');

	const me = $derived(session.me as any);
	const isTraitor = $derived(me?.side === 'traitor');
	const canWrite = $derived(session.event?.phase === 'game' && me?.alive !== false && (me?.paralyzedUntil ?? 0) <= clockState.now);
	async function setPose(ak: string) {
		try {
			await api('/t/pose', { ak });
			await loadTr();
		} catch (e) {
			error = errText(e);
		}
	}
	const secretPolls = $derived(tr.polls.filter((p) => ['murder', 'fake', 'bonus'].includes(p.kind)));
	const chain = $derived(tr.state?.task?.chain);
	const agents = $derived((tr.state?.agents ?? []).filter((a) => a.alive && a.agentName !== me?.agentName));

	async function loadThreads() {
		threads = (await api<{ threads: Thread[] }>('/t/dm')).threads;
	}

	async function loadOpen() {
		if (!open) return;
		if (open === '*') {
			msgs = (await api<{ messages: Msg[] }>('/t/traitors/messages')).messages;
			return;
		}
		const d = await api<{ agentName: string; alive: boolean; messages: Msg[] }>('/t/dm/' + open);
		openName = d.agentName;
		openAlive = d.alive;
		msgs = d.messages;
	}

	onMount(() => {
		loadThreads();
		return onTopic((topic) => {
			if (topic === 'dm' || topic === 'traitors' || topic === 'reconnect') {
				loadThreads();
				loadOpen();
			}
		});
	});

	async function show(ak: string) {
		open = ak;
		msgs = [];
		error = '';
		await loadOpen();
	}

	async function send() {
		error = '';
		try {
			await api(open === '*' ? '/t/traitors/messages' : '/t/dm/' + open, { body });
			body = '';
			await loadOpen();
			loadThreads();
		} catch (e) {
			error = errText(e);
		}
	}
</script>

<main class="page">
	{#if !open}
		<h1>{t('tr.dm.title')}</h1>
		<p class="help">ℹ️ {t('tr.help.dm')}</p>
		{#if isTraitor}<p class="help">🗡 {t('tr.help.dmTraitor')}</p>{/if}
		{#if canWrite}
			<div class="card row">
				<select class="grow" bind:value={pick} aria-label={t('tr.dm.new')}>
					<option value="">{t('tr.dm.pick')}</option>
					{#each agents as a (a.ak)}<option value={a.ak}>{a.agentName}</option>{/each}
				</select>
				<button disabled={!pick} onclick={() => show(pick)}>{t('tr.dm.new')}</button>
			</div>
		{/if}
		<div class="card">
			<ul class="list">
				{#if isTraitor}
					<li>
						<button class="thread" onclick={() => show('*')}>
							<b>{t('tr.tb.thread')}</b>
							{#if secretPolls.length}<span class="badge red">!</span>{/if}
						</button>
					</li>
				{/if}
				{#each threads as th (th.ak)}
					<li>
						<button class="thread" onclick={() => show(th.ak)}>
							<b class:gone={!th.alive}>{th.agentName}</b>
							<span class="muted">{th.mine ? t('tr.dm.you') + ': ' : ''}{th.last}</span>
						</button>
					</li>
				{/each}
			</ul>
			{#if !threads.length && !isTraitor}<p class="muted">{t('tr.dm.empty')}</p>{/if}
		</div>
	{:else}
		<button class="ghost" onclick={() => (open = '')}>{t('tr.dm.back')}</button>
		<h1>{open === '*' ? t('tr.tb.title') : openName}</h1>
		{#if open === '*'}
			<p class="help">ℹ️ {t('tr.help.tb')}</p>
			<div class="card">
				<h2>{t('tr.pose.title')}</h2>
				<p class="help">🗡 {t('tr.show.lie')}</p>
				<select value={tr.state?.identity?.poseGone ? '!' : (tr.state?.identity?.pose ?? '')} onchange={(e) => setPose((e.currentTarget as HTMLSelectElement).value)}>
					{#if tr.state?.identity?.poseGone}<option value="!" disabled>{t('tr.pose.gone')}</option>{/if}
					<option value="">{t('tr.show.asMe', { agent: (session.me as any)?.agentName ?? '' })}</option>
					{#each (tr.state?.agents ?? []).filter((a) => a.alive && a.agentName !== (session.me as any)?.agentName) as a (a.ak)}
						<option value={a.ak}>{t('tr.show.as', { agent: a.agentName })}</option>
					{/each}
				</select>
			</div>
		{/if}

		{#if open === '*'}
			{#if chain && tr.state?.phase === 'task'}
				<div class="card">
					<p>{t('tr.chain.traitor', { scans: chain.scans, streak: chain.streak, need: chain.need })}</p>
					<p><b>{t(chain.ok ? 'tr.chain.ok' : 'tr.chain.open')}</b></p>
					{#if !chain.ok}<p class="help">🗡 {t('tr.chain.again', { s: tr.state?.task?.rescanSeconds ?? 30 })}</p>{/if}
				</div>
			{/if}
			{#each secretPolls as p (p.id)}<TrPoll poll={p} />{/each}
		{/if}

		{#if canWrite && (open === '*' || openAlive)}
			<div class="card row">
				<input class="grow" bind:value={body} maxlength="500" placeholder={t('tr.dm.placeholder')} onkeydown={(e) => e.key === 'Enter' && body.trim() && send()} />
				<button disabled={!body.trim()} onclick={send}>{t('tr.board.send')}</button>
			</div>
		{:else if open !== '*' && !openAlive}
			<p class="muted">{t('tr.dm.gone')}</p>
		{:else}
			<p class="muted">{t('tr.readonly')}</p>
		{/if}
		{#if error}<p class="error">{error}</p>{/if}

		<div class="card">
			{#if !msgs.length}<p class="muted">{t('tr.dm.empty')}</p>{/if}
			<ul class="list">
				{#each msgs as m, i (i)}
					<li class="msg">
						<div>
							<span class="from" class:sys={m.system}>
								{#if open === '*'}
									{m.system ? t('tr.tb.system') : `${m.realName} (${m.agentName})`}
								{:else}
									{m.mine ? t('tr.dm.you') : openName}
								{/if}
							</span>
							<span class="time">{clock(m.at)}{m.as ? ' · ' + t('tr.dm.as', { agent: m.as }) : ''}</span>
						</div>
						<div class="body">{m.body}</div>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</main>

<style>
	.thread {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 2px;
		width: 100%;
		background: transparent;
		color: inherit;
		border: 0;
		padding: 6px 0;
		text-align: left;
		font-weight: 400;
	}
	.thread .muted {
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		max-width: 100%;
	}
	.gone {
		text-decoration: line-through;
	}
	.sys {
		color: var(--red);
	}
</style>
