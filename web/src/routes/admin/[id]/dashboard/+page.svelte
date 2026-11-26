<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';
	import { factionName, roleName, clock, countdown, type FactionInfo } from '$lib/i18n.svelte';

	interface DashFaction extends FactionInfo {
		members: number;
		treasury: number;
		wallets: number;
		total: number;
		missionIncome: number;
		missionsDone: number;
		fragments: number;
		spent: number;
		paidOut: number;
		paralyzed: number;
		convicted: number;
	}
	interface WalletRow {
		agentName: string;
		realName: string;
		factionId: number;
		wallet: number;
	}
	interface Dash {
		event: { id: number; name: string; phase: string; act: number; actStartedAt: number };
		actNames: string[];
		now: number;
		kpis: {
			supply: number;
			wallets: number;
			treasuries: number;
			minted: number;
			burned: number;
			payouts: number;
			transfers: number;
			transferCount: number;
			players: number;
			paralyzed: number;
			missionsTotal: number;
			missionsReleased: number;
			claimsPending: number;
			claimsDone: number;
			abilityUses: number;
			abilityUses15m: number;
		};
		factions: DashFaction[];
		flows: { category: string; dir: 'in' | 'out'; amount: number; count: number }[];
		timeline: { t: number; totals: Record<string, number> }[];
		abilities: { ability: string; count: number; results: Record<string, number> }[];
		recent: { at: number; ability: string; result: string; actor: string; actorFactionId: number; target?: string; targetFactionId?: number }[];
		hq: { at: number; kind: 'beat' | 'trigger'; text: string }[];
		richest: WalletRow[];
		poorest: WalletRow[];
	}

	const id = Number(page.params.id);
	let d = $state<Dash | null>(null);
	let error = $state('');
	let now = $state(Math.floor(Date.now() / 1000));

	async function load() {
		try {
			d = await api<Dash>(`/admin/events/${id}/dashboard`);
			now = d.now;
		} catch (e: any) {
			if (e?.status === 401) location.href = '/admin';
			error = e?.code ?? 'error';
		}
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const tick = setInterval(() => (now += 1), 1000);
		const poll = setInterval(load, 15000);
		return () => {
			stop();
			clearInterval(tick);
			clearInterval(poll);
		};
	});

	// Categorical slots (validated for the dark panel surface #161b22, adjacent pairs: CVD ΔE ≥ 11, contrast ≥ 3:1).
	// Colour follows the faction (its position in the fixed faction order), never its rank.
	const SERIES = ['#338ced', '#e76624', '#00a888', '#d28e05'];
	const IN_COLOR = '#338ced';
	const OUT_COLOR = '#eb6263';

	const colorOf = (fid: number) => {
		const i = d?.factions.findIndex((f) => f.id === fid) ?? -1;
		return SERIES[i >= 0 ? i % SERIES.length : 0];
	};
	const fname = (fid: number) => factionName(d?.factions.find((f) => f.id === fid));

	const flowLabel: Record<string, string> = {
		start: 'Start',
		missions: 'Mise',
		bounties: 'Odměny za vrahy',
		medic: 'Léčení',
		aid: 'Pomoc Ústředí',
		final_bonus: 'Prémie za fragmenty',
		admin: 'Ruční úpravy',
		stickers: 'Jed',
		false_accusations: 'Křivá obvinění',
		hacker: 'Hack',
		analyst: 'Analýza',
		forger: 'Padělky',
		counterintel: 'Prověrky'
	};
	const resultLabel: Record<string, string> = {
		ok: 'ok',
		paralyzed: 'paralyzován',
		immune: 'imunní (šéf)',
		guarded: 'bodyguard zachránil',
		blocked: 'zablokováno',
		healed: 'vyléčen',
		protect: 'ochrana',
		reveal: 'prověřeno',
		wrong: 'omyl',
		correct: 'trefa'
	};
	function abilityLabel(a: string): string {
		if (a === 'accuse') return 'Obvinění vraha';
		if (a === 'sticker_claim') return 'Aktivace nálepky';
		return roleName(a);
	}
	function triggerLabel(key: string): string {
		const n = key.split('_').pop();
		if (key === 'first_hit') return 'První zásah jedem';
		if (key === 'first_conviction') return 'První usvědčený vrah';
		if (key === 'fragments_3') return 'Tři fragmenty nalezeny';
		if (key === 'fragments_all') return 'Všechny fragmenty rozebrány';
		if (key === 'end_bonus') return 'Prémie za fragmenty';
		if (key.startsWith('epidemic_')) return `Epidemie paralýzy (akt ${n})`;
		if (key.startsWith('runaway_')) return `Pomoc nejchudší frakci (akt ${n})`;
		if (key.startsWith('quiet_')) return `Podezřelé ticho (akt ${n})`;
		if (key.startsWith('bailout_')) return `Nouzová půjčka: ${fname(Number(n))}`;
		return key;
	}

	const regular = $derived(d?.factions.filter((f) => !f.independent) ?? []);
	const leaderId = $derived(regular.length ? regular.reduce((a, b) => (b.total > a.total ? b : a)).id : 0);
	const elapsed = $derived(d && d.event.actStartedAt ? now - d.event.actStartedAt : 0);
	const flowsIn = $derived(d?.flows.filter((f) => f.dir === 'in') ?? []);
	const flowsOut = $derived(d?.flows.filter((f) => f.dir === 'out') ?? []);
	const flowMax = $derived(Math.max(1, ...(d?.flows.map((f) => f.amount) ?? [1])));

	// ---- Line chart: fortune over time ----
	let chartW = $state(900);
	const chartH = 300;
	const pad = { l: 44, r: 130, t: 12, b: 28 };
	let hover = $state<number | null>(null);

	const series = $derived(
		(d?.factions ?? []).filter((f) => !f.independent || f.members > 0).map((f) => ({ id: f.id, name: factionName(f), color: colorOf(f.id) }))
	);
	const tl = $derived(d?.timeline ?? []);
	const t0 = $derived(tl.length ? tl[0].t : 0);
	const t1 = $derived(tl.length ? tl[tl.length - 1].t : 1);
	const yMax = $derived.by(() => {
		let m = 10;
		for (const p of tl) for (const s of series) m = Math.max(m, p.totals[s.id] ?? 0);
		const step = m > 200 ? 50 : m > 80 ? 20 : 10;
		return Math.ceil(m / step) * step;
	});
	const x = (t: number) => pad.l + ((t - t0) / Math.max(1, t1 - t0)) * (chartW - pad.l - pad.r);
	const y = (v: number) => pad.t + (1 - v / yMax) * (chartH - pad.t - pad.b);
	const yTicks = $derived([0, 0.25, 0.5, 0.75, 1].map((k) => Math.round(yMax * k)));
	const xTicks = $derived.by(() => {
		if (tl.length < 2) return [] as number[];
		const n = 5;
		return Array.from({ length: n + 1 }, (_, i) => t0 + ((t1 - t0) * i) / n);
	});
	function path(fid: number): string {
		return tl.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)},${y(p.totals[fid] ?? 0).toFixed(1)}`).join(' ');
	}
	// End labels, nudged apart so they never overlap.
	const endLabels = $derived.by(() => {
		if (!tl.length) return [] as { id: number; name: string; color: string; v: number; y: number }[];
		const last = tl[tl.length - 1];
		const items = series.map((s) => ({ ...s, v: last.totals[s.id] ?? 0, y: y(last.totals[s.id] ?? 0) })).sort((a, b) => a.y - b.y);
		for (let i = 1; i < items.length; i++) if (items[i].y - items[i - 1].y < 15) items[i].y = items[i - 1].y + 15;
		return items;
	});
	function onMove(e: PointerEvent) {
		if (!tl.length) return;
		const rect = (e.currentTarget as SVGElement).getBoundingClientRect();
		const px = e.clientX - rect.left;
		let best = 0;
		for (let i = 1; i < tl.length; i++) if (Math.abs(x(tl[i].t) - px) < Math.abs(x(tl[best].t) - px)) best = i;
		hover = best;
	}
</script>

<main class="page dash">
	<p><a href={`/admin/${id}`}>← Event</a> · <a href={`/admin/${id}/story`}>Příběh a mise</a></p>
	{#if !d}
		<p class="muted">{error || 'Načítám…'}</p>
	{:else}
		<div class="row head">
			<h1 class="grow">Dashboard Ústředí · {d.event.name}</h1>
			<span class="badge gold">{d.event.phase}</span>
			{#if d.event.act > 0}
				<span class="badge">akt {d.event.act} – {d.actNames[d.event.act]} · {countdown(elapsed)}</span>
			{/if}
		</div>

		<section class="tiles">
			<div class="tile">
				<div class="label">V oběhu</div>
				<div class="value">{d.kpis.supply}</div>
				<div class="sub">peněženky {d.kpis.wallets} · pokladny {d.kpis.treasuries}</div>
			</div>
			<div class="tile">
				<div class="label">Vydáno / spáleno</div>
				<div class="value">{d.kpis.minted} <span class="slash">/</span> {d.kpis.burned}</div>
				<div class="sub">spáleno {d.kpis.minted ? Math.round((100 * d.kpis.burned) / d.kpis.minted) : 0} % vydaného</div>
			</div>
			<div class="tile">
				<div class="label">Výplaty šéfů</div>
				<div class="value">{d.kpis.payouts}</div>
				<div class="sub">{d.kpis.payouts === 0 && d.event.phase === 'game' ? 'šéfové zatím neplatí!' : 'z pokladen do peněženek'}</div>
			</div>
			<div class="tile">
				<div class="label">Převody mezi hráči</div>
				<div class="value">{d.kpis.transfers}</div>
				<div class="sub">{d.kpis.transferCount}× převod</div>
			</div>
			<div class="tile" class:warn={d.kpis.paralyzed >= 3}>
				<div class="label">Paralyzovaní teď</div>
				<div class="value">{d.kpis.paralyzed}</div>
				<div class="sub">z {d.kpis.players} hráčů</div>
			</div>
			<div class="tile" class:warn={d.kpis.claimsPending > 0}>
				<div class="label">Mise</div>
				<div class="value">{d.kpis.claimsDone}</div>
				<div class="sub">
					splněno · odemčeno {d.kpis.missionsReleased}/{d.kpis.missionsTotal}
					{#if d.kpis.claimsPending > 0}· <a href={`/admin/${id}/story`}>{d.kpis.claimsPending} ke schválení</a>{/if}
				</div>
			</div>
			<div class="tile">
				<div class="label">Použití schopností</div>
				<div class="value">{d.kpis.abilityUses}</div>
				<div class="sub">posledních 15 min: {d.kpis.abilityUses15m}</div>
			</div>
		</section>

		<div class="card">
			<h2>Frakce</h2>
			<div class="scroll">
				<table>
					<thead>
						<tr>
							<th>Frakce</th><th class="n">Agenti</th><th class="n">Pokladna</th><th class="n">Peněženky</th><th class="n">Majetek</th>
							<th class="n">Z misí</th><th class="n">Mise</th><th class="n">Fragmenty</th><th class="n">Utraceno</th><th class="n">Vyplaceno</th>
							<th class="n">Paralýza</th><th class="n">Usvědč.</th>
						</tr>
					</thead>
					<tbody>
						{#each d.factions as f (f.id)}
							<tr class:leader={f.id === leaderId}>
								<td><span class="swatch" style:background={colorOf(f.id)}></span>{factionName(f)} {#if f.id === leaderId}<span class="badge gold">vede</span>{/if}</td>
								<td class="n">{f.members}</td>
								<td class="n">{f.independent ? '—' : f.treasury}</td>
								<td class="n">{f.wallets}</td>
								<td class="n strong">{f.total}</td>
								<td class="n">{f.missionIncome}</td>
								<td class="n">{f.missionsDone}</td>
								<td class="n">{f.fragments}</td>
								<td class="n">{f.spent}</td>
								<td class="n">{f.independent ? '—' : f.paidOut}</td>
								<td class="n">{f.paralyzed}</td>
								<td class="n">{f.convicted}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</div>

		<div class="card">
			<h2>Majetek v čase</h2>
			<div class="legend">
				{#each series as s (s.id)}
					<span><span class="swatch" style:background={s.color}></span>{s.name}</span>
				{/each}
			</div>
			<div class="chart" bind:clientWidth={chartW}>
				{#if tl.length < 2}
					<p class="muted">Graf se ukáže, jakmile hra poběží pár minut.</p>
				{:else}
					<svg
						width={chartW}
						height={chartH}
						role="img"
						aria-label="Majetek frakcí v čase"
						onpointermove={onMove}
						onpointerleave={() => (hover = null)}
					>
						{#each yTicks as v (v)}
							<line class="grid" x1={pad.l} x2={chartW - pad.r} y1={y(v)} y2={y(v)} />
							<text class="axis" x={pad.l - 6} y={y(v) + 4} text-anchor="end">{v}</text>
						{/each}
						{#each xTicks as t (t)}
							<text class="axis" x={x(t)} y={chartH - 8} text-anchor="middle">{clock(t)}</text>
						{/each}
						{#each series as s (s.id)}
							<path d={path(s.id)} fill="none" stroke={s.color} stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
						{/each}
						{#each endLabels as l (l.id)}
							<text class="end" x={chartW - pad.r + 8} y={l.y + 4}>{l.v} · {l.name.length > 16 ? l.name.slice(0, 15) + '…' : l.name}</text>
						{/each}
						{#if hover !== null}
							{@const p = tl[hover]}
							<line class="cross" x1={x(p.t)} x2={x(p.t)} y1={pad.t} y2={chartH - pad.b} />
							{#each series as s (s.id)}
								<circle cx={x(p.t)} cy={y(p.totals[s.id] ?? 0)} r="5" fill={s.color} stroke="var(--panel)" stroke-width="2" />
							{/each}
						{/if}
					</svg>
					{#if hover !== null}
						{@const p = tl[hover]}
						<div class="tooltip" style:left={`${Math.min(x(p.t) + 12, chartW - 220)}px`}>
							<strong>{clock(p.t)}</strong>
							{#each [...series].sort((a, b) => (p.totals[b.id] ?? 0) - (p.totals[a.id] ?? 0)) as s (s.id)}
								<div class="row tip"><span class="swatch" style:background={s.color}></span><span class="grow">{s.name}</span><strong>{p.totals[s.id] ?? 0}</strong></div>
							{/each}
						</div>
					{/if}
				{/if}
			</div>
			<p class="muted">Majetek frakce = pokladna + peněženky jejích skutečných členů. Nezávislí jako samostatná řada (součet peněženek).</p>
		</div>

		<div class="grid2">
			<div class="card">
				<h2>Odkud peníze přicházejí</h2>
				{#each flowsIn as f (f.category)}
					<div class="bar-row" title={`${flowLabel[f.category] ?? f.category}: ${f.amount} dukátů v ${f.count} platbách`}>
						<span class="bl">{flowLabel[f.category] ?? f.category}</span>
						<span class="track"><span class="bar" style:width={`${(100 * f.amount) / flowMax}%`} style:background={IN_COLOR}></span></span>
						<span class="bv">+{f.amount}</span>
					</div>
				{:else}
					<p class="muted">Nic.</p>
				{/each}
				<h2 style="margin-top: 16px">Kam peníze mizí</h2>
				{#each flowsOut as f (f.category)}
					<div class="bar-row" title={`${flowLabel[f.category] ?? f.category}: ${f.amount} dukátů v ${f.count} platbách`}>
						<span class="bl">{flowLabel[f.category] ?? f.category}</span>
						<span class="track"><span class="bar" style:width={`${(100 * f.amount) / flowMax}%`} style:background={OUT_COLOR}></span></span>
						<span class="bv">−{f.amount}</span>
					</div>
				{:else}
					<p class="muted">Zatím nikdo nic neutratil.</p>
				{/each}
			</div>

			<div class="card help">
				<h2>Jak číst ekonomiku</h2>
				<ul>
					<li><strong>V oběhu</strong> = všechny peněženky + pokladny frakcí.</li>
					<li><strong>Vydáno</strong> = co do hry dalo Ústředí (start, mise, odměny, pomoc). <strong>Spáleno</strong> = co ze hry odešlo za schopnosti a pokuty.</li>
					<li><strong>Majetek frakce</strong> = pokladna + peněženky skutečných členů (dvojitý agent se počítá své skutečné frakci). Vyhrává nejvyšší.</li>
					<li>Zdravá hra: podíl spáleného během večera roste a šéfové vyplácejí lidi. Když výplaty šéfů stojí na nule, popíchněte šéfy – agenti bez peněz nemůžou hackovat ani analyzovat.</li>
					<li>Když jedna frakce uteče (1,4× druhé a o 20+), automatický trigger pošle nejchudší frakci pomoc. Frakce pod 5 dukátů v pokladně dostane jednou nouzovou půjčku.</li>
					<li>Ticho 20 minut bez akce spustí popíchnutí na Veřejné; vlastní hlášení můžete odvysílat ze stránky Příběh a mise.</li>
				</ul>
			</div>
		</div>

		<div class="grid2">
			<div class="card">
				<h2>Schopnosti</h2>
				<table>
					<thead><tr><th>Schopnost</th><th class="n">Použito</th><th>Výsledky</th></tr></thead>
					<tbody>
						{#each d.abilities as a (a.ability)}
							<tr>
								<td>{abilityLabel(a.ability)}</td>
								<td class="n">{a.count}</td>
								<td class="muted">{Object.entries(a.results).map(([k, v]) => `${resultLabel[k] ?? k} ${v}`).join(' · ')}</td>
							</tr>
						{:else}
							<tr><td colspan="3" class="muted">Zatím nic.</td></tr>
						{/each}
					</tbody>
				</table>
			</div>

			<div class="card">
				<h2>Peněženky</h2>
				<div class="grid2 inner">
					<div>
						<h3>Nejbohatší</h3>
						<ul class="list">
							{#each d.richest as w (w.agentName)}
								<li class="row"><span class="grow">{w.agentName} <span class="muted">{w.realName} · {fname(w.factionId)}</span></span><strong>{w.wallet}</strong></li>
							{/each}
						</ul>
					</div>
					<div>
						<h3>Nejchudší</h3>
						<ul class="list">
							{#each d.poorest as w (w.agentName)}
								<li class="row"><span class="grow">{w.agentName} <span class="muted">{w.realName} · {fname(w.factionId)}</span></span><strong>{w.wallet}</strong></li>
							{/each}
						</ul>
					</div>
				</div>
			</div>
		</div>

		<div class="grid2">
			<div class="card">
				<h2>Poslední akce</h2>
				<ul class="list feed">
					{#each d.recent as r, i (i)}
						<li>
							<span class="muted">{clock(r.at)}</span>
							<strong>{r.actor}</strong> <span class="muted">({fname(r.actorFactionId)})</span>
							· {abilityLabel(r.ability)}
							{#if r.target}→ <strong>{r.target}</strong>{:else if r.targetFactionId}→ {fname(r.targetFactionId)}{/if}
							{#if r.result}<span class="badge">{resultLabel[r.result] ?? r.result}</span>{/if}
						</li>
					{:else}
						<li class="muted">Zatím nic.</li>
					{/each}
				</ul>
			</div>

			<div class="card">
				<h2>Ústředí – odvysíláno</h2>
				<ul class="list feed">
					{#each d.hq as h, i (i)}
						<li>
							<span class="muted">{clock(h.at)}</span>
							{#if h.kind === 'trigger'}<span class="badge gold">auto</span> {triggerLabel(h.text)}{:else}{h.text}{/if}
						</li>
					{:else}
						<li class="muted">Zatím nic.</li>
					{/each}
				</ul>
			</div>
		</div>
	{/if}
</main>

<style>
	.dash {
		max-width: 1400px;
		padding-bottom: 40px;
	}
	.head {
		margin-bottom: 12px;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
		gap: 12px;
		margin-bottom: 14px;
	}
	.tile {
		background: var(--panel);
		border: 1px solid var(--line);
		border-radius: var(--radius);
		padding: 12px 14px;
	}
	.tile.warn {
		border-color: var(--gold);
	}
	.tile .label {
		color: var(--muted);
		font-size: 0.75rem;
		text-transform: uppercase;
		letter-spacing: 0.08em;
	}
	.tile .value {
		font-size: 2rem;
		font-weight: 700;
		line-height: 1.2;
		font-variant-numeric: tabular-nums;
	}
	.tile .slash {
		color: var(--muted);
		font-weight: 400;
	}
	.tile .sub {
		color: var(--muted);
		font-size: 0.85rem;
	}
	.scroll {
		overflow-x: auto;
	}
	.n {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.strong {
		font-weight: 700;
	}
	tr.leader td {
		background: rgba(212, 175, 55, 0.08);
	}
	.swatch {
		display: inline-block;
		width: 10px;
		height: 10px;
		border-radius: 2px;
		margin-right: 6px;
		vertical-align: middle;
	}
	.legend {
		display: flex;
		flex-wrap: wrap;
		gap: 16px;
		margin-bottom: 8px;
		font-size: 0.9rem;
	}
	.chart {
		position: relative;
		width: 100%;
	}
	svg {
		display: block;
		touch-action: none;
	}
	.grid {
		stroke: var(--line);
		stroke-width: 1;
	}
	.axis {
		fill: var(--muted);
		font-size: 11px;
	}
	.end {
		fill: var(--text);
		font-size: 12px;
	}
	.cross {
		stroke: var(--muted);
		stroke-width: 1;
		stroke-dasharray: 3 3;
	}
	.tooltip {
		position: absolute;
		top: 8px;
		width: 210px;
		background: var(--panel-2);
		border: 1px solid var(--line);
		border-radius: 8px;
		padding: 8px 10px;
		font-size: 0.85rem;
		pointer-events: none;
	}
	.tip {
		gap: 4px;
		margin-top: 2px;
	}
	.grid2 {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(420px, 1fr));
		gap: 14px;
	}
	.grid2.inner {
		grid-template-columns: 1fr 1fr;
	}
	.bar-row {
		display: grid;
		grid-template-columns: 150px 1fr 60px;
		align-items: center;
		gap: 8px;
		margin: 2px 0;
	}
	.bl {
		font-size: 0.9rem;
	}
	.track {
		height: 14px;
	}
	.bar {
		display: block;
		height: 14px;
		min-width: 2px;
		border-radius: 0 4px 4px 0;
	}
	.bv {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.help ul {
		margin: 0;
		padding-left: 18px;
	}
	.help li {
		margin-bottom: 6px;
	}
	.feed {
		max-height: 420px;
		overflow-y: auto;
	}
	.feed .badge {
		margin-left: 4px;
	}
</style>
