<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { onTopic } from '$lib/live';
	import { session, clockState, syncClock, refreshMe, factionById } from '$lib/session.svelte';
	import { t, factionName, roleName, countdown, clock, errText } from '$lib/i18n.svelte';
	import QrScanner from '$lib/QrScanner.svelte';
	import QrCode from '$lib/QrCode.svelte';

	interface Abilities {
		roles: { role: string }[] | null;
		now: number;
		accuse: { bonus: number; penalty: number };
		identity: { code: string };
		assassin?: { stickers: { code: string; status: string; usedAt: number }[]; freeLeft: number; price: number };
		seducer?: {
			pending?: { realName: string; expiresAt: number };
			results: { realName: string; agentName: string; factionId: number; at: number }[];
		};
		seducedBy: { realName: string; at: number }[];
		seducedPending?: { realName: string; expiresAt: number };
		hacker?: { price: number; minutes: number; active: { factionId: number; until: number }[] };
		analyst?: { price: number; results: { agentName: string; realName?: string; blocked: boolean; at: number }[] };
		medic?: { cooldownUntil: number; reward: number; epidemic: boolean };
		bodyguard?: { protege?: { id: number; realName: string }; changeAt?: number };
		counterintel?: {
			price: number;
			alerts: { id: number; ability: string; result: string; targetAgent?: string; actorRealName?: string; at: number }[];
		};
		forger?: { price: number; minutes: number; forgeries: { code: string; agentName: string; factionId: number; until: number }[] };
		gossip?: boolean;
		sleeper?: { awakened: string };
	}
	interface ChannelMessage {
		id: number;
		agentName: string;
		body: string;
		at: number;
	}

	let ab = $state<Abilities | null>(null);
	let players = $state<{ id: number; realName: string; convictedAssassin: boolean }[]>([]);
	let agents = $state<string[]>([]);
	let scanning = $state(false);
	let armedCode = $state('');
	let scanMsg = $state('');
	let identity = $state<{ agentName: string; factionId: number } | null>(null);
	let error = $state('');
	let showId = $state(false);

	let seduceTarget = $state(0);
	let seducedBy = $state(0);
	let accused = $state(0);
	let sedMsg = $state('');
	let vicMsg = $state('');
	let accMsg = $state('');

	let hackTarget = $state(0);
	let hacked = $state<Record<number, ChannelMessage[]>>({});
	let analyzeName = $state('');
	let anaMsg = $state('');
	let patient = $state(0);
	let medMsg = $state('');
	let protege = $state(0);
	let bgMsg = $state('');
	let forgeName = $state('');
	let forgeFaction = $state(0);
	let shownForgery = $state('');

	const has = (role: string) => !!ab?.roles?.some((r) => r.role === role);

	async function load() {
		const d = await api<Abilities>('/abilities');
		syncClock(d.now);
		ab = d;
		players = (await api<{ players: typeof players }>('/players')).players;
		if (d.analyst || d.forger) agents = (await api<{ agents: string[] }>('/agents')).agents;
		await loadHacked();
	}

	async function loadHacked() {
		const active = ab?.hacker?.active ?? [];
		const next: Record<number, ChannelMessage[]> = {};
		for (const h of active) {
			try {
				next[h.factionId] = (await api<{ messages: ChannelMessage[] }>(`/faction/${h.factionId}/messages`)).messages;
			} catch {
				/* the hack may have just expired */
			}
		}
		hacked = next;
	}

	onMount(() => {
		load();
		const code = page.url.searchParams.get('code');
		if (code) {
			goto('/app/actions', { replaceState: true });
			handleCode(code);
		}
		const poll = setInterval(() => {
			if (ab?.hacker?.active.length) loadHacked();
		}, 15000);
		const off = onTopic((topic) => {
			if (['ability', 'me', 'money', 'missions', 'reconnect'].includes(topic)) load();
			else if (topic === 'faction' && ab?.hacker?.active.length) loadHacked();
		});
		return () => {
			clearInterval(poll);
			off();
		};
	});

	async function run(fn: () => Promise<void>) {
		error = '';
		try {
			await fn();
		} catch (e) {
			error = errText(e);
		}
	}

	async function handleCode(raw: string) {
		scanning = false;
		scanMsg = error = '';
		armedCode = '';
		identity = null;
		await run(async () => {
			const r = await api<{
				kind: string;
				state?: string;
				code?: string;
				cost?: number;
				agentName?: string;
				factionId?: number;
				title?: string;
				reward?: number;
			}>('/scan', { code: raw });
			if (r.kind === 'identity') {
				identity = { agentName: r.agentName!, factionId: r.factionId! };
				return;
			}
			if (r.kind === 'mission') {
				if (r.state === 'done') scanMsg = t('scan.mission', { title: r.title!, n: r.reward ?? 0 });
				else if (r.state === 'pending') scanMsg = t('mis.sent');
				else error = t('err.' + r.state);
				return;
			}
			if (r.kind !== 'sticker') {
				scanMsg = t('scan.unknown');
				return;
			}
			switch (r.state) {
				case 'claimed':
					scanMsg = r.cost ? t('sticker.claimedPaid', { cost: r.cost }) : t('sticker.claimed');
					load();
					break;
				case 'armed':
					armedCode = r.code!;
					break;
				case 'own':
					scanMsg = t('sticker.own');
					break;
				case 'used':
					scanMsg = t('sticker.used');
					break;
				default:
					scanMsg = t('sticker.inactive');
			}
		});
	}

	async function resolveSticker(onMe: boolean) {
		error = '';
		try {
			const r = await api<{ state: string; bonus?: number }>('/sticker/resolve', { code: armedCode, onMe });
			armedCode = '';
			if (r.state === 'reported') scanMsg = r.bonus ? t('sticker.reportedBonus', { n: r.bonus }) : t('sticker.reported');
			else if (r.state === 'paralyzed') scanMsg = t('sticker.paralyzed');
			else if (r.state === 'guarded') scanMsg = t('sticker.guarded');
			else scanMsg = t('sticker.immune');
			refreshMe();
		} catch (e) {
			armedCode = '';
			error = errText(e);
		}
	}

	const seduce = () =>
		run(async () => {
			sedMsg = '';
			const r = await api<{ matched: boolean }>('/seduce', { playerId: Number(seduceTarget) });
			if (r.matched) sedMsg = t('sed.matched');
			await load();
		});

	const seducedMe = () =>
		run(async () => {
			vicMsg = '';
			await api('/seduced', { playerId: Number(seducedBy) });
			await load();
		});

	const accuse = () =>
		run(async () => {
			accMsg = '';
			const r = await api<{ correct: boolean; bonus?: number; penalty?: number; voided?: number }>('/accuse', {
				playerId: Number(accused)
			});
			if (r.correct) accMsg = r.bonus ? t('acc.correct', { n: r.bonus, v: r.voided ?? 0 }) : t('acc.correctNoBonus');
			else accMsg = t('acc.wrong', { n: r.penalty ?? 0 });
			accused = 0;
			await load();
			refreshMe();
		});

	const hack = () =>
		run(async () => {
			await api('/hack', { factionId: Number(hackTarget) });
			hackTarget = 0;
			await load();
		});

	const analyze = () =>
		run(async () => {
			anaMsg = '';
			const r = await api<{ realName?: string; blocked?: boolean }>('/analyze', { agentName: analyzeName });
			anaMsg = r.blocked ? t('ana.blocked', { agent: analyzeName }) : t('ana.result', { agent: analyzeName, name: r.realName ?? '' });
			analyzeName = '';
			await load();
		});

	const heal = () =>
		run(async () => {
			medMsg = '';
			const r = await api<{ healed: boolean; reward?: number }>('/heal', { playerId: Number(patient) });
			medMsg = r.healed ? t('med.healed', { n: r.reward ?? 0 }) : t('med.notParalyzed');
			patient = 0;
			await load();
		});

	const protect = () =>
		run(async () => {
			bgMsg = '';
			await api('/protect', { playerId: Number(protege) });
			bgMsg = t('bg.saved');
			protege = 0;
			await load();
		});

	const reveal = (useId: number) =>
		run(async () => {
			await api('/counterintel/reveal', { useId });
			await load();
		});

	const forge = () =>
		run(async () => {
			const r = await api<{ code: string }>('/forge', { agentName: forgeName, factionId: Number(forgeFaction) });
			shownForgery = r.code;
			forgeName = '';
			await load();
		});

	const inGame = $derived(session.event?.phase === 'game');
	const left = (until?: number) => (until ? until - clockState.now : 0);
	const hackable = $derived(
		session.factions.filter(
			(f) => !f.independent && f.id !== session.me?.factionId && f.id !== (session.me?.realFactionId ?? session.me?.factionId)
		)
	);
	const ciResult = (r: string) => {
		const s = t('ci.res.' + r);
		return s === 'ci.res.' + r ? r : s;
	};
</script>

<main class="page">
	{#if !inGame}
		<div class="card"><p>{t('fac.waiting')}</p></div>
	{:else if ab}
		<!-- Scanner -->
		<div class="card">
			<h2>{t('scan.title')}</h2>
			{#if scanning}
				<QrScanner onCode={handleCode} onClose={() => (scanning = false)} />
			{:else}
				<button onclick={() => (scanning = true)}>{t('scan.open')}</button>
			{/if}
			{#if armedCode}
				<div class="alert">
					<p><strong>{t('sticker.armedQ')}</strong></p>
					<div class="row">
						<button class="danger" onclick={() => resolveSticker(true)}>{t('sticker.onMe')}</button>
						<button onclick={() => resolveSticker(false)}>{t('sticker.onOther')}</button>
					</div>
					<p class="muted">{t('sticker.onMeNote')}</p>
				</div>
			{/if}
			{#if identity}
				<div class="idcard">
					<div class="muted">{t('scan.identity')}</div>
					<div class="big">{identity.agentName}</div>
					<div>{factionName(factionById(identity.factionId))}</div>
					<p class="muted">{t('scan.identityNote')}</p>
				</div>
			{/if}
			{#if scanMsg}<p class="success">{scanMsg}</p>{/if}
		</div>

		{#if error}<p class="error">{error}</p>{/if}

		<!-- Assassin -->
		{#if ab.assassin}
			<div class="card">
				<h2>{t('asn.title')}</h2>
				<p class="muted">{t('asn.howto')}</p>
				<p>{t('asn.free', { n: ab.assassin.freeLeft, price: ab.assassin.price })}</p>
				<h3>{t('asn.stickers')}</h3>
				<ul class="list">
					{#each ab.assassin.stickers as s (s.code)}
						<li class="row">
							<span class="mono grow">{s.code}</span>
							<span class="badge" class:gold={s.status === 'armed'} class:red={s.status === 'used'}>{t('asn.status.' + s.status)}</span>
							{#if s.usedAt}<span class="muted">{clock(s.usedAt)}</span>{/if}
						</li>
					{:else}
						<li class="muted">{t('asn.none')}</li>
					{/each}
				</ul>
			</div>
		{/if}

		<!-- Seducer -->
		{#if ab.seducer}
			<div class="card">
				<h2>{t('sed.title')}</h2>
				<p class="muted">{t('sed.text')}</p>
				<label for="st">{t('sed.who')}</label>
				<select id="st" bind:value={seduceTarget}>
					<option value={0}>—</option>
					{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
				</select>
				<button style="margin-top: 10px" disabled={!seduceTarget} onclick={seduce}>{t('sed.go')}</button>
				{#if ab.seducer.pending && left(ab.seducer.pending.expiresAt) > 0}
					<p class="muted">{t('sed.pending', { name: ab.seducer.pending.realName, time: countdown(left(ab.seducer.pending.expiresAt)) })}</p>
				{/if}
				{#if sedMsg}<p class="success">{sedMsg}</p>{/if}
				{#if ab.seducer.results.length}
					<h3 style="margin-top: 14px">{t('sed.results')}</h3>
					<ul class="list">
						{#each ab.seducer.results as r (r.at + r.realName)}
							<li>
								{t('sed.result', { name: r.realName, agent: r.agentName, faction: factionName(factionById(r.factionId)) })}
								<span class="muted"> · {clock(r.at)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/if}

		<!-- Hacker -->
		{#if ab.hacker}
			<div class="card">
				<h2>{roleName('hacker')}</h2>
				<p class="muted">{t('hack.text', { price: ab.hacker.price, min: ab.hacker.minutes })}</p>
				{#if hackable.length}
					<label for="hk">{t('hack.target')}</label>
					<select id="hk" bind:value={hackTarget}>
						<option value={0}>—</option>
						{#each hackable as f (f.id)}<option value={f.id}>{factionName(f)}</option>{/each}
					</select>
					<button style="margin-top: 10px" disabled={!hackTarget} onclick={hack}>{t('hack.go')}</button>
				{:else}
					<p class="muted">{t('hack.none')}</p>
				{/if}
				{#each ab.hacker.active as h (h.factionId)}
					{#if left(h.until) > 0}
						<div class="tap">
							<div class="row">
								<strong class="grow">{factionName(factionById(h.factionId))}</strong>
								<span class="badge gold">{t('hack.active', { time: countdown(left(h.until)) })}</span>
							</div>
							<ul class="list">
								{#each hacked[h.factionId] ?? [] as m (m.id)}
									<li><strong>{m.agentName}</strong>: {m.body} <span class="muted">· {clock(m.at)}</span></li>
								{:else}
									<li class="muted">{t('hack.empty')}</li>
								{/each}
							</ul>
						</div>
					{/if}
				{/each}
			</div>
		{/if}

		<!-- Analyst -->
		{#if ab.analyst}
			<div class="card">
				<h2>{roleName('analyst')}</h2>
				<p class="muted">{t('ana.text', { price: ab.analyst.price })}</p>
				<label for="an">{t('ana.who')}</label>
				<select id="an" bind:value={analyzeName}>
					<option value="">—</option>
					{#each agents as a (a)}<option value={a}>{a}</option>{/each}
				</select>
				<button style="margin-top: 10px" disabled={!analyzeName} onclick={analyze}>{t('ana.go')}</button>
				{#if anaMsg}<p class="success">{anaMsg}</p>{/if}
				{#if ab.analyst.results.length}
					<h3 style="margin-top: 14px">{t('ana.history')}</h3>
					<ul class="list">
						{#each ab.analyst.results as r (r.at + r.agentName)}
							<li>
								{r.blocked ? t('ana.blocked', { agent: r.agentName }) : t('ana.result', { agent: r.agentName, name: r.realName ?? '?' })}
								<span class="muted"> · {clock(r.at)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/if}

		<!-- Medic -->
		{#if ab.medic}
			<div class="card">
				<div class="row">
					<h2 class="grow">{roleName('medic')}</h2>
					{#if ab.medic.epidemic}<span class="badge red">{t('med.epidemic')}</span>{/if}
				</div>
				<p class="muted">{t('med.text', { n: ab.medic.reward })}</p>
				<label for="md">{t('med.who')}</label>
				<select id="md" bind:value={patient}>
					<option value={0}>—</option>
					{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
				</select>
				{#if left(ab.medic.cooldownUntil) > 0}
					<p class="muted">{t('med.cooldown', { time: countdown(left(ab.medic.cooldownUntil)) })}</p>
				{:else}
					<button style="margin-top: 10px" disabled={!patient} onclick={heal}>{t('med.go')}</button>
				{/if}
				{#if medMsg}<p class="success">{medMsg}</p>{/if}
			</div>
		{/if}

		<!-- Bodyguard -->
		{#if ab.bodyguard}
			<div class="card">
				<h2>{roleName('bodyguard')}</h2>
				<p class="muted">{t('bg.text')}</p>
				<p>{ab.bodyguard.protege ? t('bg.current', { name: ab.bodyguard.protege.realName }) : t('bg.none')}</p>
				{#if left(ab.bodyguard.changeAt) > 0}
					<p class="muted">{t('bg.changeAt', { time: countdown(left(ab.bodyguard.changeAt)) })}</p>
				{:else}
					<label for="bg">{t('bg.who')}</label>
					<select id="bg" bind:value={protege}>
						<option value={0}>—</option>
						{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
					</select>
					<button style="margin-top: 10px" disabled={!protege} onclick={protect}>{t('bg.go')}</button>
				{/if}
				{#if bgMsg}<p class="success">{bgMsg}</p>{/if}
			</div>
		{/if}

		<!-- Counterintelligence -->
		{#if ab.counterintel}
			<div class="card">
				<h2>{roleName('counterintel')}</h2>
				<p class="muted">{t('ci.text', { price: ab.counterintel.price })}</p>
				<ul class="list">
					{#each ab.counterintel.alerts as a (a.id)}
						<li>
							<div class="row">
								<span class="grow">
									<strong>{roleName(a.ability)}</strong>
									{#if a.targetAgent}{t('ci.target', { agent: a.targetAgent })}{/if}
									<span class="muted"> · {ciResult(a.result)} · {clock(a.at)}</span>
								</span>
								{#if !a.actorRealName}
									<button class="ghost" onclick={() => reveal(a.id)}>{t('ci.reveal', { n: ab.counterintel.price })}</button>
								{/if}
							</div>
							{#if a.actorRealName}<div class="gold">{t('ci.actor', { name: a.actorRealName })}</div>{/if}
						</li>
					{:else}
						<li class="muted">{t('ci.empty')}</li>
					{/each}
				</ul>
			</div>
		{/if}

		<!-- Forger -->
		{#if ab.forger}
			<div class="card">
				<h2>{roleName('forger')}</h2>
				<p class="muted">{t('forge.text', { price: ab.forger.price, min: ab.forger.minutes })}</p>
				<label for="fn">{t('forge.name')}</label>
				<input id="fn" list="agent-names" bind:value={forgeName} maxlength="40" />
				<datalist id="agent-names">
					{#each agents as a (a)}<option value={a}></option>{/each}
				</datalist>
				<label for="ff">{t('forge.faction')}</label>
				<select id="ff" bind:value={forgeFaction}>
					<option value={0}>—</option>
					{#each session.factions as f (f.id)}<option value={f.id}>{factionName(f)}</option>{/each}
				</select>
				<button style="margin-top: 10px" disabled={!forgeName.trim() || !forgeFaction} onclick={forge}>{t('forge.go')}</button>
				{#if ab.forger.forgeries.length}
					<h3 style="margin-top: 14px">{t('forge.list')}</h3>
					<ul class="list">
						{#each ab.forger.forgeries.filter((f) => left(f.until) > 0) as f (f.code)}
							<li>
								<div class="row">
									<span class="grow">
										{f.agentName} · {factionName(factionById(f.factionId))}
										<span class="muted"> · {t('forge.valid', { time: countdown(left(f.until)) })}</span>
									</span>
									<button class="ghost" onclick={() => (shownForgery = shownForgery === f.code ? '' : f.code)}>
										{shownForgery === f.code ? t('forge.hide') : t('forge.show')}
									</button>
								</div>
								{#if shownForgery === f.code}<QrCode code={f.code} label={f.agentName} />{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/if}

		<!-- Gossip -->
		{#if ab.gossip}
			<div class="card">
				<h2>{roleName('gossip')}</h2>
				<p class="muted">{t('gos.text')}</p>
				<a class="btn ghost" href="/app/public">{t('gos.go')}</a>
			</div>
		{/if}

		<!-- Sleeper -->
		{#if ab.sleeper}
			<div class="card">
				<h2>{roleName('sleeper')}</h2>
				<p>{ab.sleeper.awakened ? t('slp.awake', { role: roleName(ab.sleeper.awakened) }) : t('slp.waiting')}</p>
			</div>
		{/if}

		<!-- Everybody: my ID card -->
		<div class="card">
			<h2>{t('id.title')}</h2>
			<p class="muted">{t('id.text')}</p>
			<button class="ghost" onclick={() => (showId = !showId)}>{showId ? t('id.hide') : t('id.show')}</button>
			{#if showId}<QrCode code={ab.identity.code} label={session.me?.agentName ?? ''} />{/if}
		</div>

		<!-- Everybody: seduced -->
		<div class="card">
			<h2>{t('vic.title')}</h2>
			<p class="muted">{t('vic.text')}</p>
			<label for="sb">{t('vic.who')}</label>
			<select id="sb" bind:value={seducedBy}>
				<option value={0}>—</option>
				{#each players as p (p.id)}<option value={p.id}>{p.realName}</option>{/each}
			</select>
			<button style="margin-top: 10px" disabled={!seducedBy} onclick={seducedMe}>{t('vic.go')}</button>
			{#if ab.seducedPending && left(ab.seducedPending.expiresAt) > 0}
				<p class="muted">{t('vic.pending', { name: ab.seducedPending.realName, time: countdown(left(ab.seducedPending.expiresAt)) })}</p>
			{/if}
			{#if vicMsg}<p class="success">{vicMsg}</p>{/if}
			{#each ab.seducedBy as s (s.at + s.realName)}
				<p class="warn">{t('vic.by', { name: s.realName })} <span class="muted">· {clock(s.at)}</span></p>
			{/each}
		</div>

		<!-- Everybody: catch an assassin -->
		<div class="card">
			<h2>{t('acc.title')}</h2>
			<p class="muted">{t('acc.text', { bonus: ab.accuse.bonus, penalty: ab.accuse.penalty })}</p>
			<label for="ac">{t('acc.who')}</label>
			<select id="ac" bind:value={accused}>
				<option value={0}>—</option>
				{#each players as p (p.id)}
					<option value={p.id}>{p.realName}{p.convictedAssassin ? ` (${t('acc.convicted')})` : ''}</option>
				{/each}
			</select>
			<button style="margin-top: 10px" disabled={!accused} onclick={accuse}>{t('acc.go')}</button>
			{#if accMsg}<p class="success">{accMsg}</p>{/if}
			{#if players.some((p) => p.convictedAssassin)}
				<h3 style="margin-top: 14px">{t('acc.convictedList')}</h3>
				<ul class="list">
					{#each players.filter((p) => p.convictedAssassin) as p (p.id)}
						<li>☠ {p.realName}</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}
</main>

<style>
	.alert {
		margin-top: 14px;
		padding: 12px;
		border: 2px solid var(--red);
		border-radius: var(--radius);
	}
	.idcard {
		margin-top: 14px;
		padding: 12px;
		border: 1px dashed var(--gold);
		border-radius: var(--radius);
	}
	.big {
		font-size: 1.4rem;
		font-weight: 600;
	}
	.tap {
		margin-top: 14px;
		padding: 10px;
		border: 1px solid var(--line);
		border-radius: var(--radius);
	}
	.gold {
		color: var(--gold);
	}
	.warn {
		color: #ffb4a8;
	}
</style>
