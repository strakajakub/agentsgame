<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock, refreshMe, factionById } from '$lib/session.svelte';
	import { t, countdown, errText, actName } from '$lib/i18n.svelte';

	interface Mission {
		id: number;
		act: number;
		kind: 'manual' | 'code' | 'mole';
		scope: string;
		tag?: string;
		title: string;
		body: string;
		reward: number;
		exclusive: boolean;
		status: 'open' | 'pending' | 'done' | 'rejected' | 'taken';
		retryAt?: number;
		answer?: string;
	}

	let act = $state(0);
	let missions = $state<Mission[]>([]);
	let agents = $state<string[]>([]);
	let answers = $state<Record<number, string>>({});
	let msgs = $state<Record<number, { ok: boolean; text: string }>>({});
	let busy = $state(0);

	async function load() {
		const d = await api<{ act: number; actName: string; missions: Mission[]; now: number }>('/missions');
		syncClock(d.now);
		act = d.act;
		missions = d.missions;
		if (!agents.length && missions.some((m) => m.kind === 'mole')) {
			agents = (await api<{ agents: string[] }>('/agents')).agents;
		}
	}

	onMount(() => {
		load();
		return onTopic((topic) => {
			if (['missions', 'event', 'reconnect'].includes(topic)) load();
		});
	});

	async function claim(m: Mission) {
		busy = m.id;
		delete msgs[m.id];
		try {
			const r = await api<{ status: string; reward?: number }>(`/missions/${m.id}/claim`, { answer: answers[m.id] ?? '' });
			if (r.status === 'done') msgs[m.id] = { ok: true, text: t('mis.done', { n: r.reward ?? m.reward }) };
			else if (r.status === 'pending') msgs[m.id] = { ok: true, text: t('mis.sent') };
			else msgs[m.id] = { ok: false, text: t('mis.wrongMole') };
			answers[m.id] = '';
			await load();
			refreshMe();
		} catch (e) {
			msgs[m.id] = { ok: false, text: errText(e) };
		} finally {
			busy = 0;
		}
	}

	const inGame = $derived(session.event?.phase === 'game' || session.event?.phase === 'ended');
	const canClaim = $derived(session.event?.phase === 'game');
	const independent = $derived(!!factionById(session.me?.realFactionId ?? session.me?.factionId)?.independent);
	const acts = $derived([...new Set(missions.map((m) => m.act))].sort((a, b) => b - a));
	const left = (until?: number) => (until ? until - clockState.now : 0);
	const open = (m: Mission) => m.status === 'open' || m.status === 'rejected';
</script>

<main class="page">
	{#if !inGame || !act}
		<div class="card"><p>{t('mis.waiting')}</p></div>
	{:else}
		<h1>{t('mis.act', { n: act, name: actName(session.event?.acts, act) })}</h1>
		{#if !missions.length}
			<div class="card"><p class="muted">{t('mis.none')}</p></div>
		{/if}
		{#each acts as a (a)}
			{#if a !== act}<h2 class="past">{t('act.header', { n: a, name: actName(session.event?.acts, a) })}</h2>{/if}
			{#each missions.filter((m) => m.act === a) as m (m.id)}
				<div class="card" class:dim={m.status === 'done' || m.status === 'taken'}>
					<div class="row">
						<h3 class="grow">{m.title}</h3>
						<span class="badge" class:gold={m.status === 'done'} class:red={m.status === 'taken' || m.status === 'rejected'}>
							{t('mis.status.' + m.status)}
						</span>
					</div>
					{#if m.body}<p>{m.body}</p>{/if}
					<p class="muted">
						{independent ? t('mis.rewardWallet', { n: m.reward }) : t('mis.reward', { n: m.reward })}
						{#if m.exclusive}<span class="badge">{t('mis.exclusive')}</span>{/if}
						{#if m.tag === 'fragment'}<span class="badge gold">{t('mis.fragment')}</span>{/if}
					</p>
					{#if m.answer && m.status !== 'open'}
						<p class="muted">{t('mis.yourAnswer', { a: m.answer })}</p>
					{/if}

					{#if canClaim && open(m)}
						{#if m.kind === 'code'}
							<label for={`c${m.id}`}>{t('mis.code')}</label>
							<input id={`c${m.id}`} class="mono" autocapitalize="characters" bind:value={answers[m.id]} />
							<p class="muted">{t('mis.codeHint')}</p>
							<button disabled={!answers[m.id]?.trim() || busy === m.id} onclick={() => claim(m)}>{t('mis.submit')}</button>
						{:else if m.kind === 'mole'}
							{#if left(m.retryAt) > 0}
								<p class="muted">{t('mis.retry', { time: countdown(left(m.retryAt)) })}</p>
							{:else}
								<label for={`m${m.id}`}>{t('mis.mole')}</label>
								<select id={`m${m.id}`} bind:value={answers[m.id]}>
									<option value="">—</option>
									{#each agents as name (name)}<option value={name}>{name}</option>{/each}
								</select>
								<button style="margin-top: 10px" disabled={!answers[m.id] || busy === m.id} onclick={() => claim(m)}>{t('mis.submit')}</button>
							{/if}
						{:else}
							<label for={`a${m.id}`}>{t('mis.answer')}</label>
							<textarea id={`a${m.id}`} maxlength="300" bind:value={answers[m.id]}></textarea>
							<button style="margin-top: 8px" disabled={busy === m.id} onclick={() => claim(m)}>{t('mis.report')}</button>
						{/if}
					{/if}
					{#if msgs[m.id]}<p class={msgs[m.id].ok ? 'success' : 'error'}>{msgs[m.id].text}</p>{/if}
				</div>
			{/each}
		{/each}
	{/if}
</main>

<style>
	.dim {
		opacity: 0.65;
	}
	.past {
		margin-top: 20px;
	}
</style>
