<script lang="ts">
	// Print sheets of the traitors mode: chain posters, two puzzles and the rules for players.
	// A puzzle shows a code to type in: a QR cut into tiles does not scan once laid out with gaps (tested).
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import QRCode from 'qrcode';
	import { api } from '$lib/api';

	const id = Number(page.params.id);
	let eventName = $state('');
	let qr = $state<Record<string, string>>({});
	let codes = $state<Record<string, string>>({});
	let size = $state<'a4' | 'a3'>('a4');
	let rulesCopies = $state(4);
	let show = $state({ posters: true, puzzles: false, rules: true });
	let hasPuzzle = $state(false);

	// A4: 180 mm square cut 4×4, A3: 270 mm square cut 5×5.
	const grid = $derived(size === 'a3' ? 5 : 4);
	const side = $derived(size === 'a3' ? 270 : 180);

	onMount(async () => {
		const d = await api<{ event: { name: string }; codes: Record<string, string>; tasks?: Record<string, string> }>(`/admin/events/${id}/traitors`);
		eventName = d.event.name;
		codes = d.codes;
		hasPuzzle = Object.values(d.tasks ?? {}).includes('puzzle');
		show.puzzles = hasPuzzle;
		const out: Record<string, string> = {};
		for (const [kind, code] of Object.entries(d.codes)) {
			if (kind.startsWith('chain')) out[kind] = await QRCode.toDataURL(`${location.origin}/q/${code}`, { errorCorrectionLevel: 'M', margin: 2, width: 1200 });
		}
		qr = out;
	});
</script>

<div class="toolbar">
	<button onclick={() => window.print()}>Tisknout</button>
	<label><input type="checkbox" bind:checked={show.posters} /> plakáty Řetěz</label>
	{#if hasPuzzle}
		<label><input type="checkbox" bind:checked={show.puzzles} /> puzzle</label>
		<label
			>formát puzzle
			<select bind:value={size}>
				<option value="a4">A4 (16 dílků)</option>
				<option value="a3">A3 (25 dílků)</option>
			</select></label
		>
	{/if}
	<label><input type="checkbox" bind:checked={show.rules} /> pravidla</label>
	<label>kopií pravidel <input type="number" min="1" max="60" bind:value={rulesCopies} style="width: 70px" /></label>
	<span class="muted">V dialogu tisku vypněte záhlaví a zápatí, měřítko 100 %.</span>
</div>

{#if show.posters}
	{#each [['chain1', 'ŘETĚZ I'], ['chain2', 'ŘETĚZ II']] as [kind, title] (kind)}
		<section class="sheet poster">
			<p class="stamp-p">Přísně tajné · {eventName}</p>
			<h1>{title}</h1>
			{#if qr[kind]}<img src={qr[kind]} alt={title} />{/if}
			<ol>
				<li>Naskenujte v aplikaci: <b>Akce → Skener</b>.</li>
				<li>Každý smí skenovat <b>jen jednou za kolo</b>.</li>
				<li>Věrní musí skenovat <b>těsně po sobě</b>. Jediný zrádce v řadě ji přeruší.</li>
				<li>Povede-li se řada, Ústředí pravdivě odtajní jednoho agenta. Nepovede-li se, odtajní lež.</li>
			</ol>
			<p class="foot">Plakát nesundávejte a nikam nepřenášejte.</p>
		</section>
	{/each}
{/if}

{#if show.puzzles && hasPuzzle}
	{#each [['puzzleA', 'A', 'Pravdivé odtajnění jednoho agenta'], ['puzzleB', 'B', 'Nedotknutelnost jednoho agenta na jednu noc']] as [kind, letter, reward] (kind)}
		{@const code = codes[kind] ?? ''}
		{@const ink = letter === 'B' ? '#14306b' : '#7a1010'}
		<section class="sheet puzzle">
			<p class="cut-note">
				PUZZLE {letter} ({letter === 'B' ? 'modré' : 'červené'}) · {reward} · rozstříhejte podle čar na {grid * grid} dílků, okraje odstřihněte · {eventName}
			</p>
			<div class="board" style={`width: ${side}mm; height: ${side}mm`}>
				<!-- The code is only readable once the puzzle is assembled: every character lies across a cut. -->
				<svg viewBox="0 0 100 100">
					<rect x="0" y="0" width="100" height="100" fill="#fff" />
					{#each Array(9) as _, i (i)}
						<circle cx={letter === 'B' ? 100 : 0} cy="50" r={(i + 1) * 12} fill="none" stroke={ink} stroke-opacity="0.22" stroke-width="1.6" />
						<line x1={i * 14 - 20} y1="0" x2={i * 14 + 30} y2="100" stroke={ink} stroke-opacity="0.12" stroke-width="0.8" />
					{/each}
					{#each [0, 1] as row (row)}
						{#each code.slice(row * 4, row * 4 + 4).split('') as ch, i (i)}
							<text class="glyph" x={15.5 + i * 23} y={(row ? 100 - 100 / grid : 100 / grid) + 9.5} fill={ink}>{ch}</text>
						{/each}
					{/each}
					<text class="mid" x="50" y="47" fill={ink}>PUZZLE {letter}</text>
					<text class="mid small" x="50" y="54.5" fill={ink}>kód opište do aplikace: Akce → Skener → „Nebo zadejte kód“</text>
					<text class="mid small" x="50" y="59" fill={ink}>čtěte po řádcích, zleva doprava</text>
					{#each Array(grid - 1) as _, i (i)}
						<line class="cut" x1={((i + 1) * 100) / grid} y1="0" x2={((i + 1) * 100) / grid} y2="100" />
						<line class="cut" x1="0" y1={((i + 1) * 100) / grid} x2="100" y2={((i + 1) * 100) / grid} />
					{/each}
					<rect class="cut" x="0" y="0" width="100" height="100" fill="none" />
				</svg>
			</div>
		</section>
	{/each}
{/if}

{#if show.rules}
	<section class="rules-wrap">
		{#each Array(Number(rulesCopies) || 1) as _, i (i)}
			<article class="rules">
				<h2>ZRÁDCI · pravidla pro agenty</h2>
				<p>
					Mezi námi jsou <b>zrádci</b>. Znají se navzájem a každou noc někoho zavraždí. Ostatní jsou <b>věrní</b> a snaží se zrádce odhalit a
					popravit. Kdo jste, zjistíte v aplikaci (<b>Hra → podržte tajnou kartu</b>).
				</p>
				<p>
					<b>Dvě jména.</b> V aplikaci vystupujete pod <b>agentním jménem</b>. Nikdo neví, kdo se za kterým jménem skrývá. Popravuje se ale
					<b>skutečný člověk</b>. Hádanka večera: který agent je zrádce a kdo to je doopravdy?
				</p>
				<p><b>Kolo</b> (asi 35 minut, celkem 5 kol):</p>
				<ol>
					<li><b>Úkol</b> ve skutečném světě. Věrní ho chtějí splnit, zrádci nenápadně pokazit.</li>
					<li><b>Odměna.</b> Za splněný úkol Ústředí odtajní, kdo je jeden agent. Po sabotáži odtajní <b>lež</b>.</li>
					<li><b>Orákulum</b> (jen v některých kolech) pravdivě řekne, zda je vybraný agent zrádce.</li>
					<li><b>Soud.</b> Poradíte se nahlas a v aplikaci hlasujete, koho popravit. Popravený odhalí, kým byl.</li>
					<li><b>Noc.</b> Zrádci tajně vyberou oběť. Ráno Ústředí oznámí oběť a někdy i stopu: agentní jméno jednoho zrádce. Dva zrádci zůstanou bez stopy až do konce.</li>
				</ol>
				<p>
					<b>Úkol je každé kolo stejný: Řetěz.</b> QR plakát musí těsně po sobě naskenovat třetina věrných, každý smí v kole skenovat jen jednou. Jediný zrádce
					v řadě ji přeruší. Jestli se řada povedla, vědí jen zrádci.
				</p>
				<p>
					<b>Schopnosti</b> (má jen někdo): <b>vrah</b> lepí jedové nálepky, kdo ji na sobě najde, naskenuje ji a 20 minut nehlasuje ani nepíše.
					<b>Medik</b> paralýzu léčí dotykem. <b>Svůdce</b> po společném přípitku zjistí vaše agentní jméno, když to oba zapíšete.
				</p>
				<p>
					<b>Ukázat identitu</b> (Akce): necháte druhého naskenovat svůj QR a on uvidí vaše skutečné i agentní jméno. Věrného, kterého takto vidělo
					dost hráčů, může Ústředí ráno veřejně prověřit ✅ (jednoho za kolo; ukázat se smíte dvěma lidem za kolo). Pozor: kdo se ukáže zrádci, toho mohou zrádci v noci zavraždit navíc. A zrádce se může za cizího agenta vydávat: přes QR, na Veřejné i ve zprávách. Co o kom víte a odkud, najdete v přehledu na záložce Hra.
				</p>
				<p>
					<b>Zakázáno:</b> ukazovat komukoli displej, půjčovat telefon, fotit cizí obrazovky. Lhát, blafovat a přísahat na cokoli je naopak
					povoleno.
				</p>
				<p>
					<b>Vyřazení</b> (popravení i zavraždění) dostanou černou nálepku, o hře mlčí a dál se baví. <b>Vyhrávají věrní</b>, když popraví
					všechny zrádce. Jinak <b>vyhrávají zrádci</b>.
				</p>
			</article>
		{/each}
	</section>
{/if}

<style>
	:global(body) {
		background: #fff;
		color: #111;
	}
	.toolbar {
		padding: 14px 16px;
		display: flex;
		flex-wrap: wrap;
		gap: 16px;
		align-items: center;
		border-bottom: 1px solid #ccc;
	}
	.toolbar label {
		color: #111;
		margin: 0;
		display: flex;
		gap: 6px;
		align-items: center;
	}
	.toolbar select,
	.toolbar input[type='number'] {
		width: auto;
		padding: 4px 8px;
	}
	.sheet {
		break-after: page;
		page-break-after: always;
		padding: 8mm;
		color: #111;
	}
	.poster {
		text-align: center;
	}
	.poster h1 {
		font-size: 44pt;
		margin: 4mm 0;
		color: #111;
	}
	.poster img {
		width: 150mm;
		height: 150mm;
	}
	.poster ol {
		text-align: left;
		font-size: 14pt;
		max-width: 160mm;
		margin: 4mm auto;
	}
	.stamp-p {
		letter-spacing: 0.2em;
		text-transform: uppercase;
		color: #a00;
		font-weight: 700;
	}
	.foot {
		color: #666;
	}
	.cut-note {
		font-size: 9pt;
		color: #555;
		margin: 0 0 3mm;
	}
	.board {
		position: relative;
		margin: 0 auto;
	}
	.board svg {
		width: 100%;
		height: 100%;
		display: block;
	}
	.glyph {
		font: 900 27px 'Courier New', monospace;
		text-anchor: middle;
	}
	.mid {
		font: 700 6px sans-serif;
		text-anchor: middle;
		letter-spacing: 0.6px;
	}
	.mid.small {
		font: 400 2.6px sans-serif;
		letter-spacing: 0;
	}
	.cut {
		stroke: #8a8a8a;
		stroke-width: 0.12;
		stroke-dasharray: 0.8 0.6;
	}
	.rules-wrap {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0;
	}
	.rules {
		break-inside: avoid;
		padding: 7mm;
		border: 1px dashed #bbb;
		font-size: 8.6pt;
		line-height: 1.32;
		color: #111;
	}
	.rules h2 {
		color: #111;
		font-size: 13pt;
		margin: 0 0 2mm;
		letter-spacing: 0.06em;
	}
	.rules p,
	.rules ol {
		margin: 0 0 1.6mm;
	}
	.rules ol {
		padding-left: 5mm;
	}
	@media print {
		.toolbar {
			display: none;
		}
		.sheet {
			padding: 0;
		}
	}
</style>
