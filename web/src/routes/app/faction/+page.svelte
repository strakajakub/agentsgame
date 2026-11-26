<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session } from '$lib/session.svelte';
	import { t, roleName, factionName, clock, errText, type FactionInfo } from '$lib/i18n.svelte';

	interface Member {
		id: number;
		agentName: string;
		chief: boolean;
		roles?: { role: string }[];
		plantedFactionId?: number;
		paralyzed?: boolean;
	}
	interface FactionView extends FactionInfo {
		treasury: number;
		displayed: boolean;
		real: boolean;
		chiefView: boolean;
		members: Member[];
		planted?: Member[];
	}
	interface ChannelMessage {
		id: number;
		agentName: string;
		body: string;
		at: number;
		mine: boolean;
	}

	const regularRoles = ['seducer', 'hacker', 'assassin', 'analyst', 'medic', 'bodyguard', 'counterintel', 'forger', 'gossip', 'sleeper'];

	let factions = $state<FactionView[]>([]);
	let allFactions = $state<FactionInfo[]>([]);
	let loaded = $state(false);
	let messages = $state<Record<number, ChannelMessage[]>>({});
	let drafts = $state<Record<number, string>>({});
	let error = $state('');
	let info = $state('');

	// chief tools
	let payTo = $state('');
	let payAmount = $state(1);
	let payNote = $state('');
	let agents = $state<string[]>([]);
	let plantTarget = $state(0);
	let plantCover = $state('analyst');

	async function load() {
		const d = await api<{ factions: FactionView[]; allFactions: FactionInfo[] }>('/faction');
		factions = d.factions;
		allFactions = d.allFactions;
		loaded = true;
		for (const f of factions) loadMessages(f.id);
		if (factions.some((f) => f.chiefView)) {
			agents = (await api<{ agents: string[] }>('/agents')).agents;
		}
	}

	async function loadMessages(id: number) {
		const d = await api<{ messages: ChannelMessage[] }>(`/faction/${id}/messages`);
		messages[id] = d.messages;
	}

	onMount(() => {
		load();
		return onTopic((topic) => {
			if (['faction', 'event', 'me', 'reconnect'].includes(topic)) load();
		});
	});

	async function post(id: number) {
		error = '';
		try {
			await api(`/faction/${id}/messages`, { body: drafts[id] ?? '' });
			drafts[id] = '';
			await loadMessages(id);
		} catch (e) {
			error = errText(e);
		}
	}

	async function payout() {
		error = info = '';
		try {
			await api('/chief/payout', { to: payTo, amount: Number(payAmount), note: payNote });
			info = t('money.sent');
			payNote = '';
			await load();
		} catch (e) {
			error = errText(e);
		}
	}

	async function plant(playerId: number) {
		error = '';
		try {
			await api('/chief/plant', { playerId, targetFactionId: Number(plantTarget), coverRole: plantCover });
			await load();
		} catch (e) {
			error = errText(e);
		}
	}

	const targets = $derived(allFactions.filter((f) => !f.independent && f.id !== session.me?.factionId));
	$effect(() => {
		if (!plantTarget && targets.length) plantTarget = targets[0].id;
	});
	const fname = (id?: number) => factionName(allFactions.find((f) => f.id === id));
</script>

<main class="page">
	{#if !loaded}
		<p class="muted">{t('common.loading')}</p>
	{:else if session.event?.phase !== 'game' && session.event?.phase !== 'ended'}
		<div class="card"><p>{t('fac.waiting')}</p></div>
	{:else if factions.length === 0}
		<div class="card"><p>{t('fac.none')}</p></div>
	{:else}
		{#each factions as f (f.id)}
			<section class="card">
				<div class="row">
					<h1 class="grow">{factionName(f)}</h1>
					{#if f.real && factions.length > 1}<span class="badge gold">{t('fac.real')}</span>{/if}
					{#if f.displayed && factions.length > 1}<span class="badge">{t('fac.displayed')}</span>{/if}
				</div>
				<p>{t('fac.treasury')}: <strong>{t('money.ducats', { n: f.treasury })}</strong></p>

				<h2>{t('fac.members')}</h2>
				<ul class="list">
					{#each f.members as m (m.id)}
						<li>
							<strong>{m.agentName}</strong>
							{#if m.chief}<span class="badge gold">{t('fac.chief')}</span>{/if}
							{#if m.paralyzed}<span class="badge red">{t('fac.paralyzed')}</span>{/if}
							{#if m.roles}
								<div class="muted">{m.roles.map((r) => roleName(r.role)).join(' · ')}</div>
							{/if}
						</li>
					{/each}
				</ul>

				{#if f.chiefView && f.planted?.length}
					<h2 style="margin-top: 16px">{t('fac.planted')}</h2>
					<ul class="list">
						{#each f.planted as m (m.id)}
							<li>
								<strong>{m.agentName}</strong>
								<div class="muted">{t('fac.plantedInto', { faction: fname(m.plantedFactionId) })}</div>
							</li>
						{/each}
					</ul>
				{/if}

				{#if f.chiefView}
					{@const unplanted = f.members.filter((m) => m.roles?.some((r) => r.role === 'double'))}
					{#if unplanted.length}
						<h2 style="margin-top: 16px">{t('fac.plant')}</h2>
						<label for="pt">{t('fac.plantTarget')}</label>
						<select id="pt" bind:value={plantTarget}>
							{#each targets as tf (tf.id)}<option value={tf.id}>{factionName(tf)}</option>{/each}
						</select>
						<label for="pc">{t('fac.plantCover')}</label>
						<select id="pc" bind:value={plantCover}>
							{#each regularRoles as r (r)}<option value={r}>{roleName(r)}</option>{/each}
						</select>
						{#each unplanted as m (m.id)}
							<div class="row" style="margin-top: 8px">
								<span class="grow">{m.agentName}</span>
								<button onclick={() => plant(m.id)}>{t('fac.plantGo')}</button>
							</div>
						{/each}
					{/if}

					<h2 style="margin-top: 16px">{t('fac.payout')}</h2>
					<label for="payto">{t('money.to')}</label>
					<select id="payto" bind:value={payTo}>
						<option value="">—</option>
						{#each agents as a (a)}<option value={a}>{a}</option>{/each}
					</select>
					<div class="row">
						<div class="grow">
							<label for="pa">{t('money.amount')}</label>
							<input id="pa" type="number" min="1" bind:value={payAmount} />
						</div>
						<div class="grow">
							<label for="pn">{t('money.note')}</label>
							<input id="pn" bind:value={payNote} maxlength="120" />
						</div>
					</div>
					<button style="margin-top: 10px" disabled={!payTo || payAmount < 1} onclick={payout}>{t('money.send')}</button>
					{#if info}<p class="success">{info}</p>{/if}
				{/if}

				<h2 style="margin-top: 16px">{t('fac.channel')}</h2>
				<div class="row">
					<input class="grow" style="width: auto" bind:value={drafts[f.id]} maxlength="1000" placeholder={t('fac.placeholder')} />
					<button disabled={!drafts[f.id]?.trim()} onclick={() => post(f.id)}>{t('pub.send')}</button>
				</div>
				<ul class="list">
					{#each messages[f.id] ?? [] as m (m.id)}
						<li class="msg">
							<span class="from">{m.agentName}</span><span class="time">{clock(m.at)}</span>
							<div class="body">{m.body}</div>
						</li>
					{/each}
				</ul>
			</section>
		{/each}
		{#if error}<p class="error">{error}</p>{/if}
	{/if}
</main>
