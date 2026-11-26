<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock } from '$lib/session.svelte';
	import { t, roleName, roleDesc, factionName, countdown, errText, type FactionInfo } from '$lib/i18n.svelte';

	interface SelFaction extends FactionInfo {
		count: number;
		roleCounts: Record<string, number>;
	}
	interface Selection {
		phase: string;
		status: {
			factions: SelFaction[];
			votes: number;
			total: number;
			needed: number;
			factionsOk: boolean;
			minFactionSize: number;
			deadline: number;
			canLock: boolean;
		};
		mine: { factionId: number; role1: string; role2: string } | null;
		voted: boolean;
		roles: string[];
		now: number;
	}

	let data = $state<Selection | null>(null);
	let factionId = $state(0);
	let picked = $state<string[]>([]);
	let message = $state('');
	let error = $state('');
	let dirty = $state(false);

	async function load() {
		const d = await api<Selection>('/selection');
		syncClock(d.now);
		data = d;
		if (!dirty && d.mine) {
			factionId = d.mine.factionId;
			picked = [d.mine.role1, d.mine.role2];
		}
	}

	onMount(() => {
		load();
		return onTopic((topic) => {
			if (topic === 'selection' || topic === 'event' || topic === 'reconnect') load();
		});
	});

	const chosen = $derived(data?.status.factions.find((f) => f.id === factionId));
	const independent = $derived(!!chosen?.independent);

	function roleDisabled(role: string): boolean {
		if (independent && (role === 'chief' || role === 'double')) return true;
		if (role === 'chief' && picked.includes('double')) return true;
		if (role === 'double' && picked.includes('chief')) return true;
		return !picked.includes(role) && picked.length >= 2;
	}

	function toggle(role: string) {
		dirty = true;
		message = '';
		picked = picked.includes(role) ? picked.filter((r) => r !== role) : [...picked, role];
	}

	function pickFaction(id: number) {
		dirty = true;
		message = '';
		factionId = id;
		const f = data?.status.factions.find((x) => x.id === id);
		if (f?.independent) picked = picked.filter((r) => r !== 'chief' && r !== 'double');
	}

	async function save() {
		error = '';
		try {
			await api('/selection/apply', { factionId, role1: picked[0], role2: picked[1] });
			dirty = false;
			message = t('sel.saved');
			await load();
		} catch (e) {
			error = errText(e);
		}
	}

	async function vote(v: boolean) {
		error = '';
		try {
			await api('/selection/vote', { vote: v });
			await load();
		} catch (e) {
			error = errText(e);
		}
	}
</script>

<main class="page">
	{#if !data}
		<p class="muted">{t('common.loading')}</p>
	{:else if data.phase === 'setup'}
		<div class="card"><p>{t('sel.notYet')}</p></div>
	{:else if data.phase !== 'selection'}
		<div class="card"><p>{t('sel.over')}</p></div>
	{:else}
		<div class="card">
			<h1>{t('sel.title')}</h1>
			<p class="muted">{t('sel.intro')}</p>
			{#if data.status.deadline}
				<p><span class="badge gold">{t('sel.deadline', { time: countdown(data.status.deadline - clockState.now) })}</span></p>
			{/if}
		</div>

		<div class="card">
			<h2>{t('sel.faction')}</h2>
			<div class="factions">
				{#each data.status.factions as f (f.id)}
					<button class="faction" class:ghost={factionId !== f.id} onclick={() => pickFaction(f.id)}>
						<span>{factionName(f)}</span>
						<small>{t('sel.applicants', { n: f.count })}</small>
					</button>
				{/each}
			</div>
			{#if independent}<p class="muted">{t('sel.indepNote')}</p>{/if}
		</div>

		{#if chosen}
			<div class="card">
				<h2>{t('sel.roles')}</h2>
				<p class="muted">{t('sel.roleCounts')}</p>
				<ul class="list">
					{#each data.roles as role (role)}
						<li>
							<label class="role" class:disabled={roleDisabled(role)}>
								<input
									type="checkbox"
									checked={picked.includes(role)}
									disabled={roleDisabled(role)}
									onchange={() => toggle(role)}
								/>
								<span class="grow">
									<strong>{roleName(role)}</strong>
									<span class="muted"> — {roleDesc(role)}</span>
								</span>
								<span class="badge">{chosen.roleCounts[role] ?? 0}</span>
							</label>
						</li>
					{/each}
				</ul>
				<button style="margin-top: 12px" disabled={picked.length !== 2} onclick={save}>{t('sel.save')}</button>
				{#if message}<p class="success">{message}</p>{/if}
			</div>
		{/if}

		<div class="card">
			<p><strong>{t('sel.votes', { n: data.status.votes, total: data.status.total })}</strong></p>
			<p class="muted">{t('sel.needed', { needed: data.status.needed })}</p>
			{#if !data.status.factionsOk}
				<p class="muted">{t('sel.factionsMin', { min: data.status.minFactionSize })}</p>
			{/if}
			{#if data.voted}
				<button class="ghost" onclick={() => vote(false)}>{t('sel.unvote')}</button>
			{:else}
				<button disabled={!data.mine} onclick={() => vote(true)}>{t('sel.vote')}</button>
			{/if}
		</div>
		{#if error}<p class="error">{error}</p>{/if}
	{/if}
</main>

<style>
	.factions {
		display: grid;
		gap: 8px;
	}
	.faction {
		display: flex;
		justify-content: space-between;
		align-items: center;
		text-align: left;
	}
	.faction small {
		font-weight: 400;
		opacity: 0.8;
	}
	.role {
		display: flex;
		gap: 10px;
		align-items: flex-start;
		margin: 0;
		color: var(--text);
		font-size: 0.95rem;
		cursor: pointer;
	}
	.role input {
		width: 20px;
		height: 20px;
		margin-top: 2px;
		flex: none;
	}
	.role.disabled {
		opacity: 0.45;
	}
</style>
