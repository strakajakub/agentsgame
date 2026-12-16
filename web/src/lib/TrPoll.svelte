<script lang="ts">
	import { api } from '$lib/api';
	import { t, errText } from '$lib/i18n.svelte';
	import { loadPolls, pollTitle, type TrPollInfo } from '$lib/traitors.svelte';

	let { poll }: { poll: TrPollInfo } = $props();
	let error = $state('');
	let busy = $state(false);

	async function vote(key: string) {
		error = '';
		busy = true;
		try {
			await api(`/t/polls/${poll.id}/vote`, { key });
			await loadPolls();
		} catch (e) {
			error = errText(e);
		} finally {
			busy = false;
		}
	}
</script>

<div class="card poll" class:secret={poll.kind === 'murder' || poll.kind === 'fake'}>
	<h2>{t(pollTitle(poll))}</h2>
	<p class="help">ℹ️ {t('tr.help.poll.' + poll.kind)}{poll.kind === 'murder' || poll.kind === 'fake' ? '' : ' ' + t('tr.help.poll.common')}</p>
	<div class="options">
		{#each poll.candidates as c (c.key)}
			<button class="opt" class:mine={poll.myVote === c.key} disabled={busy || !poll.canVote} onclick={() => vote(c.key)}>
				<span>{c.label}</span>
				{#if c.votes !== undefined}<span class="badge">{c.votes}</span>{/if}
				{#if poll.myVote === c.key}<span class="badge gold">{t('tr.poll.yours')}</span>{/if}
			</button>
		{/each}
	</div>
	<p class="muted">
		{t('tr.poll.count', { votes: poll.votes, voters: poll.voters })}.
		{poll.canVote ? t('tr.poll.change') : t('tr.poll.cant')}
	</p>
	{#if error}<p class="error">{error}</p>{/if}
</div>

<style>
	.poll {
		border-color: var(--gold);
	}
	.poll.secret {
		border-color: var(--red);
	}
	.options {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
		gap: 8px;
		margin: 10px 0;
	}
	.opt {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
		padding: 12px 6px;
		background: transparent;
		color: inherit;
		border: 1px solid var(--line);
		font-weight: 500;
	}
	.opt.mine {
		border-color: var(--gold);
		background: rgba(212, 175, 55, 0.12);
	}
</style>
