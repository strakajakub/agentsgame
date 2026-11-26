<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { refreshMe } from '$lib/session.svelte';
	import { t, clock, errText } from '$lib/i18n.svelte';

	interface Line {
		id: number;
		kind: string;
		amount: number;
		counterpart?: string;
		note?: string;
		at: number;
	}

	let wallet = $state(0);
	let lines = $state<Line[]>([]);
	let treasury = $state<number | null>(null);
	let treasuryLines = $state<Line[]>([]);
	let agents = $state<string[]>([]);
	let to = $state('');
	let amount = $state(1);
	let error = $state('');
	let info = $state('');

	async function load() {
		const d = await api<{ wallet: number; lines: Line[]; treasury?: number; treasuryLines?: Line[] }>('/money');
		wallet = d.wallet;
		lines = d.lines;
		treasury = d.treasury ?? null;
		treasuryLines = d.treasuryLines ?? [];
	}

	onMount(() => {
		load();
		api<{ agents: string[] }>('/agents').then((d) => (agents = d.agents));
		return onTopic((topic) => {
			if (topic === 'money' || topic === 'faction' || topic === 'reconnect') load();
		});
	});

	async function send() {
		error = info = '';
		try {
			await api('/money/transfer', { to, amount: Number(amount) });
			info = t('money.sent');
			await load();
			refreshMe();
		} catch (e) {
			error = errText(e);
		}
	}

	const label = (l: Line) => t('money.kind.' + l.kind, { name: l.counterpart ?? '' });
</script>

<main class="page">
	<h1>{t('money.title')}</h1>

	<div class="card">
		<div class="row">
			<span class="grow">{t('money.wallet')}</span>
			<strong class="amount">{t('money.ducats', { n: wallet })}</strong>
		</div>
		{#if treasury !== null}
			<div class="row" style="margin-top: 6px">
				<span class="grow">{t('money.treasury')}</span>
				<strong class="amount">{t('money.ducats', { n: treasury })}</strong>
			</div>
		{/if}
	</div>

	<div class="card">
		<h2>{t('money.transfer')}</h2>
		<label for="to">{t('money.to')}</label>
		<select id="to" bind:value={to}>
			<option value="">—</option>
			{#each agents as a (a)}<option value={a}>{a}</option>{/each}
		</select>
		<label for="amt">{t('money.amount')}</label>
		<input id="amt" type="number" min="1" bind:value={amount} />
		<button style="margin-top: 12px" disabled={!to || amount < 1} onclick={send}>{t('money.send')}</button>
		{#if error}<p class="error">{error}</p>{/if}
		{#if info}<p class="success">{info}</p>{/if}
	</div>

	<div class="card">
		<h2>{t('money.history')}</h2>
		<ul class="list">
			{#each lines as l (l.id)}
				<li class="row">
					<span class="grow">{label(l)}{#if l.note}<span class="muted"> · {l.note}</span>{/if}</span>
					<span class="muted">{clock(l.at)}</span>
					<strong class:neg={l.amount < 0}>{l.amount > 0 ? '+' : ''}{l.amount}</strong>
				</li>
			{/each}
		</ul>
	</div>

	{#if treasury !== null}
		<div class="card">
			<h2>{t('money.treasury')}</h2>
			<ul class="list">
				{#each treasuryLines as l (l.id)}
					<li class="row">
						<span class="grow">{label(l)}{#if l.note}<span class="muted"> · {l.note}</span>{/if}</span>
						<span class="muted">{clock(l.at)}</span>
						<strong class:neg={l.amount < 0}>{l.amount > 0 ? '+' : ''}{l.amount}</strong>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</main>

<style>
	.amount {
		color: var(--gold);
		font-size: 1.2rem;
	}
	.neg {
		color: #ff8a80;
	}
</style>
