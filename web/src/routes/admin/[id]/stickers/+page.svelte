<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import QRCode from 'qrcode';
	import { api } from '$lib/api';

	const id = Number(page.params.id);
	let items = $state<{ code: string; qr: string }[]>([]);
	let onlyFree = $state(true);
	let all = $state<{ code: string; status: string }[]>([]);

	async function render() {
		const list = onlyFree ? all.filter((s) => s.status === 'free') : all;
		items = await Promise.all(
			list.map(async (s) => ({ code: s.code, qr: await QRCode.toDataURL(`${location.origin}/q/${s.code}`, { margin: 1, width: 240 }) }))
		);
	}

	onMount(async () => {
		all = (await api<{ stickers: { code: string; status: string }[] }>(`/admin/events/${id}/stickers`)).stickers;
		render();
	});
</script>

<div class="toolbar">
	<button onclick={() => window.print()}>Tisknout</button>
	<label><input type="checkbox" bind:checked={onlyFree} onchange={render} /> jen neaktivované</label>
	<span class="muted">Nálepky „jed“ – rozdejte vrahům nebo dejte do směnárny.</span>
</div>

<div class="sheet">
	{#each items as s (s.code)}
		<div class="sticker">
			<img src={s.qr} alt="" />
			<span class="skull">☠</span>
			<span class="code">{s.code}</span>
		</div>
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
	.toolbar label {
		display: flex;
		gap: 6px;
		align-items: center;
		color: #111;
		margin: 0;
	}
	.toolbar input {
		width: auto;
	}
	.sheet {
		display: grid;
		grid-template-columns: repeat(auto-fill, 30mm);
		gap: 4mm;
		padding: 0 16px 16px;
	}
	.sticker {
		width: 30mm;
		height: 36mm;
		border: 1px dashed #aaa;
		border-radius: 3mm;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		break-inside: avoid;
	}
	img {
		width: 24mm;
		height: 24mm;
	}
	.skull {
		font-size: 9pt;
	}
	.code {
		font-family: ui-monospace, monospace;
		font-size: 7pt;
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
