<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { session, refreshMe, factionById } from '$lib/session.svelte';
	import { t, ui, roleName, roleDesc, factionName, type Lang } from '$lib/i18n.svelte';
	import { enablePush, pushEnabled, pushSupported, isIOS, isStandalone } from '$lib/push';

	let revealed = $state(false);
	let pushOn = $state(false);
	let pushInfo = $state('');

	onMount(async () => {
		pushOn = await pushEnabled();
	});

	const me = $derived(session.me!);
	const notPlanted = $derived(me.isDouble && me.realFactionId === me.factionId);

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

	function hold(on: boolean) {
		revealed = on;
	}
</script>

<main class="page">
	<div class="card">
		<div class="row">
			<h1 class="grow">{t('dossier.title')}</h1>
			<span class="stamp">Top secret</span>
		</div>

		<button
			class="reveal"
			class:on={revealed}
			onpointerdown={() => hold(true)}
			onpointerup={() => hold(false)}
			onpointerleave={() => hold(false)}
			onpointercancel={() => hold(false)}
			oncontextmenu={(e) => e.preventDefault()}
		>
			{#if revealed}
				<dl>
					<dt>{t('dossier.codename')}</dt>
					<dd class="big">{me.agentName}</dd>
					<dt>{t('dossier.code')}</dt>
					<dd class="mono big">{me.agentCode}</dd>
					{#if me.factionId}
						<dt>{t('dossier.faction')}</dt>
						<dd>{factionName(factionById(me.factionId))}</dd>
					{/if}
					{#if me.isDouble && me.realFactionId}
						<dt>{t('dossier.realFaction')}</dt>
						<dd class="gold">{factionName(factionById(me.realFactionId))}</dd>
					{/if}
					<dt>{t('dossier.roles')}</dt>
					<dd>
						{#if me.roles?.length}
							{#each me.roles as r (r.role)}
								<div>
									<strong>{roleName(r.role)}</strong>
									{#if r.cover}<span class="muted"> · {roleName(r.cover)}</span>{/if}
									<div class="muted">{roleDesc(r.role)}</div>
								</div>
							{/each}
						{:else}
							<span class="muted">{t('dossier.noRoles')}</span>
						{/if}
					</dd>
				</dl>
			{:else}
				<span class="hint">{t('dossier.hold')}</span>
			{/if}
		</button>
		<p class="muted">{t('dossier.holdHint')}</p>
	</div>

	{#if me.isChief}
		<div class="card"><p>{t('dossier.chief')}</p></div>
	{/if}
	{#if me.roles?.some((r) => r.role === 'sleeper' && !r.cover)}
		<div class="card"><p>{t('dossier.sleeper')}</p></div>
	{/if}
	{#if me.isDouble}
		<div class="card">
			<p>{t('dossier.double')}</p>
			{#if notPlanted}<p class="muted">{t('dossier.notPlanted')}</p>{/if}
		</div>
	{/if}

	<div class="card">
		<div class="row">
			<span class="grow">{t('dossier.wallet')}</span>
			<strong class="gold">{t('money.ducats', { n: me.wallet })}</strong>
		</div>
	</div>

	<div class="card">
		<label for="lang">{t('dossier.lang')}</label>
		<div class="row" id="lang">
			<button class:ghost={ui.lang !== 'cs'} onclick={() => setLang('cs')}>Čeština</button>
			<button class:ghost={ui.lang !== 'en'} onclick={() => setLang('en')}>English</button>
		</div>

		<div style="margin-top: 16px">
			{#if pushOn}
				<span class="badge gold">{t('dossier.pushOn')}</span>
			{:else}
				<button class="ghost" onclick={turnOnPush}>{t('dossier.push')}</button>
			{/if}
			{#if pushInfo}<p class="muted">{pushInfo}</p>{/if}
			{#if isIOS() && !isStandalone()}<p class="muted">{t('dossier.iosHint')}</p>{/if}
		</div>

		<div style="margin-top: 16px">
			<button class="ghost" onclick={logout}>{t('dossier.logout')}</button>
		</div>
	</div>
</main>

<style>
	.reveal {
		display: block;
		width: 100%;
		min-height: 180px;
		margin: 12px 0;
		background: repeating-linear-gradient(-45deg, #1b222c, #1b222c 12px, #171d25 12px, #171d25 24px);
		border: 1px dashed var(--gold);
		color: var(--text);
		text-align: left;
		user-select: none;
		-webkit-user-select: none;
		touch-action: none;
	}
	.reveal.on {
		background: var(--panel-2);
	}
	.hint {
		display: block;
		text-align: center;
		color: var(--gold);
		padding: 60px 0;
	}
	dl {
		margin: 0;
	}
	dt {
		color: var(--muted);
		font-size: 0.75rem;
		text-transform: uppercase;
		letter-spacing: 0.08em;
		margin-top: 8px;
		font-weight: 400;
	}
	dd {
		margin: 2px 0 0;
		font-weight: 500;
	}
	.big {
		font-size: 1.5rem;
	}
	.gold {
		color: var(--gold);
	}
</style>
