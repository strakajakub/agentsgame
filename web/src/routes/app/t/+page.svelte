<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { session, clockState, refreshMe } from '$lib/session.svelte';
	import { t, ui, countdown, errText, roleName, type Lang } from '$lib/i18n.svelte';
	import { tr, loadTr } from '$lib/traitors.svelte';
	import { enablePush, pushEnabled, pushSupported, isIOS, isStandalone } from '$lib/push';
	import TrPoll from '$lib/TrPoll.svelte';

	let revealed = $state(false);
	let whoShown = $state(false);
	let toastWith = $state('');
	let error = $state('');
	let pushOn = $state(false);
	let pushInfo = $state('');

	onMount(async () => {
		pushOn = await pushEnabled();
	});

	const me = $derived(session.me as any);
	const st = $derived(tr.state);
	const ability = $derived(me?.roles?.[0]?.role as string | undefined);
	const left = $derived(st ? st.phaseStartedAt + st.phaseSeconds - clockState.now : 0);
	const task = $derived(st?.task);
	// Polls of the traitors live on their secret board, not here where a neighbour could glance at them.
	// Who is who, as far as this player knows: claims with the way he learned them.
	const knownOf = (id: number) => (tr.state?.known ?? []).filter((k) => k.id === id && k.alive);
	const freeAgents = $derived.by(() => {
		const taken = new Set((tr.state?.known ?? []).filter((k) => k.alive).map((k) => k.agentName));
		return (tr.state?.agents ?? []).filter((a) => a.alive && !taken.has(a.agentName)).map((a) => a.agentName);
	});
	const polls = $derived(tr.polls.filter((p) => !['murder', 'fake', 'bonus'].includes(p.kind)));
	const instruction = $derived(
		!st ? '' : st.phase === 'task' ? t('tr.do.task.' + (task?.kind ?? 'none')) : t('tr.do.' + st.phase)
	);
	const others = $derived((st?.alive ?? []).filter((p) => p.id !== me?.id));
	const nameOf = (id: number) => st?.alive.find((p) => p.id === id)?.realName ?? st?.dead.find((p) => p.id === id)?.realName ?? '?';

	async function toast() {
		error = '';
		try {
			await api('/t/toast', { playerId: Number(toastWith) });
			toastWith = '';
			await loadTr();
		} catch (e) {
			error = errText(e);
		}
	}

	async function setLang(lang: Lang) {
		ui.lang = lang;
		await api('/me/lang', { lang });
		refreshMe();
	}

	async function turnOnPush() {
		pushInfo = '';
		if (!pushSupported()) {
			pushInfo = isIOS() && !isStandalone() ? t('dossier.iosHint') : t('dossier.pushUnsupported');
			return;
		}
		try {
			pushOn = await enablePush();
		} catch {
			pushInfo = t('dossier.pushUnsupported');
		}
	}

	async function logout() {
		await api('/logout', {});
		location.href = '/';
	}
</script>

<main class="page">
	{#if me && me.alive === false}
		<div class="card out">
			<h1>⬛ {t('tr.dead.title')}</h1>
			<p>{t('tr.dead.text')}</p>
		</div>
	{/if}

	{#if st?.phase === 'ended'}
		<div class="card won">
			<h1>{t(st.winner === 'faithful' ? 'tr.won.faithful' : 'tr.won.traitors')}</h1>
			<p>
				{t('tr.traitorsWere')}:
				{#each st.traitors ?? [] as x, i (x.agentName)}{i ? ', ' : ''}<b>{x.realName}</b> ({x.agentName}){/each}
			</p>
		</div>
	{:else if st && st.phase}
		<div class="card now">
			<div class="row">
				<h1 class="grow">{t('tr.phase.' + st.phase)}</h1>
				<span class="badge gold">{st.round}/{st.rounds}</span>
			</div>
			<p>{instruction}</p>
			<p class="help">➜ {t(st.phase === 'task' && !task?.kind ? 'tr.next.task.none' : st.phase === 'trial' && st.round >= st.rounds ? 'tr.next.trialLast' : 'tr.next.' + st.phase)}</p>
			<p class="muted">{left > 0 ? t('tr.timer', { time: countdown(left) }) : t('tr.timerOver')}</p>

			{#if st.phase === 'task' && task?.kind === 'chain'}
				<p class={task.scanned ? 'success' : 'muted'}>{t(task.scanned ? 'tr.chain.scanned' : 'tr.chain.notYet')}</p>
			{:else if st.phase === 'task' && task?.kind === 'puzzle'}
				<p>
					{t('tr.puzzle.a')}: <b>{t(task.a ? 'tr.puzzle.done' : 'tr.puzzle.todo')}</b> ·
					{t('tr.puzzle.b')}: <b>{t(task.b ? 'tr.puzzle.done' : 'tr.puzzle.todo')}</b>
				</p>
			{:else if st.phase === 'task' && task?.kind === 'toasts'}
				<p><b>{t('tr.toast.mine', { mine: task.mine, needed: task.needed })}</b></p>
				<p class="muted">{t('tr.toast.all', { percent: task.percent, quorum: task.quorum })}</p>
				{#if me?.alive}
					<div class="row">
						<select class="grow" bind:value={toastWith}>
							<option value="">{t('tr.toast.with')}</option>
							{#each others.filter((p) => !task.confirmed.includes(p.id) && !task.pending.includes(p.id)) as p (p.id)}
								<option value={p.id}>{p.realName}</option>
							{/each}
						</select>
						<button disabled={!toastWith} onclick={toast}>{t('tr.toast.send')}</button>
					</div>
				{/if}
				{#if task.confirmed.length}<p class="success">{t('tr.toast.confirmed')}: {task.confirmed.map(nameOf).join(', ')}</p>{/if}
				{#if task.pending.length}<p class="muted">{t('tr.toast.pending')}: {task.pending.map(nameOf).join(', ')}</p>{/if}
				{#if error}<p class="error">{error}</p>{/if}
			{/if}
		</div>
	{:else}
		<div class="card"><h1>{t('tr.phase.')}</h1><p class="help">ℹ️ {t('tr.help.wait')}</p></div>
	{/if}

	{#each polls as p (p.id)}
		<TrPoll poll={p} />
	{/each}

	{#if me}
		<div class="card">
			<div class="row">
				<h2 class="grow">{t('tr.id.title')}</h2>
				<span class="stamp">Top secret</span>
			</div>
			<button
				class="reveal ghost"
				onpointerdown={() => (revealed = true)}
				onpointerup={() => (revealed = false)}
				onpointerleave={() => (revealed = false)}
				oncontextmenu={(e) => e.preventDefault()}
			>
				{#if revealed}
					<span class="k">{t('tr.id.agent')}</span> <b>{me.agentName}</b><br />
					{#if me.side}
						<span class="k">{t('tr.id.side')}</span> <b class={me.side}>{t('tr.side.' + me.side)}</b><br />
						{#if tr.state?.abilities?.length}<span class="k">{t('tr.id.ability')}</span> <b>{ability ? roleName(ability) : t('tr.id.none')}</b>{/if}
						{#if me.fellows?.length}
							<br /><span class="k">{t('tr.id.fellows')}</span>
							{#each me.fellows as f (f.id)}<br /><b class:gone={!f.alive}>{f.realName}</b> ({f.agentName}){/each}
						{/if}
					{/if}
				{:else}
					{t('tr.id.hold')}
				{/if}
			</button>
			{#if revealed && me.side}
				<p>{t('tr.sideHint.' + me.side)}</p>
				{#if ability}<p>{t('tr.role.' + ability)}</p>{/if}
			{/if}
			<p class="help">ℹ️ {t('tr.help.card')}</p>
			<p class="muted">{t('tr.id.hint')}</p>
		</div>
	{/if}

	{#if st?.leaks.length}
		<div class="card"><p>🔎 {t('tr.leaks')} <b>{st.leaks.join(', ')}</b></p><p class="help">ℹ️ {t('tr.help.leaks')}</p></div>
	{/if}

	{#if st}
		<div class="card">
			<h2>{t('tr.alive', { n: st.alive.length })}</h2>
			<p class="help">ℹ️ {t('tr.help.lists')}</p>
			<button
				class="reveal ghost who-hold"
				onpointerdown={() => (whoShown = true)}
				onpointerup={() => (whoShown = false)}
				onpointerleave={() => (whoShown = false)}
				oncontextmenu={(e) => e.preventDefault()}>{t('tr.who.hold')}</button
			>
			<table class="who">
				<tbody>
					{#each st.alive as p (p.id)}
						{@const k = knownOf(p.id)}
						<tr>
							<td class="who-name">{p.realName}{p.verified ? ' ✅' : ''}</td>
							<td>
								{#if whoShown}
									{#each k as x, i (i)}
										<div><b>{x.agentName}</b> <span class="how">{t('tr.how.' + x.how, { round: x.round ?? '' })}</span></div>
									{:else}
										<span class="muted">?</span>
									{/each}
								{:else}<span class="muted">•••</span>{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
			{#if st.alive.some((p) => p.verified)}<p class="help">✅ {t('tr.help.verified')}</p>{/if}
			<h2>{t('tr.agentsFree')}</h2>
			<p class="help">ℹ️ {t('tr.help.agentsFree')}</p>
			<p class="muted">{whoShown ? freeAgents.join(' · ') : '•••'}</p>
			{#if st.dead.length}
				<h2>{t('tr.dead', { n: st.dead.length })}</h2>
				<ul class="list">
					{#each st.dead as d (d.id)}
						<li>
							⬛ <b>{d.realName}</b> = {d.agentName} · {t('tr.kind.' + d.kind)}
							{#if d.side}· <span class={d.side}>{t(d.side === 'traitor' ? 'tr.wasTraitor' : 'tr.wasFaithful')}</span>{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}

	<details class="card">
		<summary>ℹ️ {t('tr.how.title')}</summary>
		<ol>
			{#each [1, 2, 3, 4, 5] as i (i)}<li>{t('tr.how.' + i)}</li>{/each}
		</ol>
	</details>

	<div class="card">
		<h2>{t('tr.settings')}</h2>
		<div class="row">
			<button class="ghost" onclick={() => setLang(ui.lang === 'cs' ? 'en' : 'cs')}>{ui.lang === 'cs' ? 'English' : 'Česky'}</button>
			<button class="ghost" disabled={pushOn} onclick={turnOnPush}>{pushOn ? t('dossier.pushOn') : t('dossier.push')}</button>
			<button class="ghost" onclick={logout}>{t('dossier.logout')}</button>
		</div>
		{#if pushInfo}<p class="muted">{pushInfo}</p>{/if}
	</div>
</main>

<style>
	.now {
		border-color: var(--gold);
	}
	.out {
		background: #000;
		border-color: #555;
	}
	.won {
		border-color: var(--gold);
		text-align: center;
	}
	.reveal {
		width: 100%;
		min-height: 110px;
		margin: 10px 0;
		line-height: 1.7;
		user-select: none;
		-webkit-user-select: none;
		touch-action: none;
		font-weight: 400;
	}
	.k {
		color: var(--muted);
		font-size: 0.85rem;
	}
	.traitor {
		color: var(--red);
	}
	.faithful {
		color: var(--gold);
	}
	.gone {
		text-decoration: line-through;
	}
	.who-hold {
		width: 100%;
		margin: 6px 0;
	}
	.who {
		width: 100%;
		border-collapse: collapse;
		margin: 8px 0 14px;
	}
	.who td {
		padding: 7px 8px 7px 0;
		border-bottom: 1px solid var(--line);
		vertical-align: top;
	}
	.who-name {
		width: 42%;
	}
	.how {
		color: var(--muted, #8a93a6);
		font-size: 0.8rem;
	}
</style>
