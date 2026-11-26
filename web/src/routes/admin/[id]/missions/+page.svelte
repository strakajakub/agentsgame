<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import QRCode from 'qrcode';
	import { api } from '$lib/api';

	interface Mission {
		id: number;
		act: number;
		kind: string;
		title: string;
		code?: string;
		reward: number;
		hidden: boolean;
	}

	const id = Number(page.params.id);
	let cards = $state<{ id: number; title: string; act: number; code: string; reward: number; qr: string }[]>([]);
	let error = $state('');
	let eventName = $state('');

	onMount(async () => {
		try {
			const d = await api<{ missions: Mission[]; event: { name: string } }>(`/admin/events/${id}/story`);
			eventName = d.event.name;
			const list = d.missions.filter((m) => m.kind === 'code' && m.code);
			cards = await Promise.all(
				list.map(async (m) => ({
					id: m.id,
					title: m.title,
					act: m.act,
					code: m.code!,
					reward: m.reward,
					qr: await QRCode.toDataURL(`${location.origin}/q/${m.code}`, { margin: 1, width: 300 })
				}))
			);
		} catch (e: any) {
			if (e?.status === 401) location.href = '/admin';
			error = e?.code ?? 'error';
		}
	});
</script>

<div class="toolbar">
	<button onclick={() => window.print()}>Tisknout</button>
	<span class="muted"
		>Karty misí s kódem (např. mrtvá schránka, fragmenty, trezor). Před hrou je ukryjte na místa ze stop v hlášeních Ústředí –
		stopy si případně upravte na stránce Příběh a mise.</span
	>
</div>
{#if error}<p class="err">{error}</p>{/if}

<div class="sheet">
	{#each cards as c (c.id)}
		<div class="card-m">
			<div class="top">{eventName} · akt {c.act}</div>
			<img src={c.qr} alt="" />
			<div class="title">{c.title}</div>
			<div class="code">{c.code}</div>
			<div class="hint">Naskenujte v aplikaci (Akce → Skener) nebo zadejte kód u mise.</div>
		</div>
	{:else}
		<p>Žádné mise s kódem.</p>
	{/each}
</div>

<style>
	:global(body) {
		background: #fff;
		color: #111;
	}
	.toolbar {
		padding: 16px;
		display: flex;
		gap: 16px;
		align-items: center;
	}
	.muted {
		color: #555;
	}
	.err {
		color: #b00;
		padding: 0 16px;
	}
	.sheet {
		display: grid;
		grid-template-columns: repeat(auto-fill, 62mm);
		gap: 6mm;
		padding: 0 16px 16px;
	}
	.card-m {
		width: 62mm;
		height: 88mm;
		border: 1px dashed #999;
		border-radius: 3mm;
		padding: 4mm;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: space-between;
		text-align: center;
		break-inside: avoid;
	}
	.top {
		font-size: 8pt;
		letter-spacing: 0.1em;
		text-transform: uppercase;
	}
	img {
		width: 40mm;
		height: 40mm;
	}
	.title {
		font-weight: 700;
		font-size: 12pt;
	}
	.code {
		font-family: ui-monospace, monospace;
		font-size: 11pt;
		letter-spacing: 0.08em;
	}
	.hint {
		font-size: 7pt;
		color: #444;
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
