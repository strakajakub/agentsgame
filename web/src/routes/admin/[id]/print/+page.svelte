<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import QRCode from 'qrcode';
	import { api } from '$lib/api';

	interface Card {
		realName: string;
		agentCode: string;
		url: string;
		qr: string;
	}

	const id = Number(page.params.id);
	let eventName = $state('');
	let cards = $state<Card[]>([]);
	let traitors = $state(false);

	onMount(async () => {
		const d = await api<{ event: { name: string; mode?: string }; players: { realName: string; agentCode: string; token: string }[] }>(`/admin/events/${id}`);
		eventName = d.event.name;
		traitors = d.event.mode === 'traitors';
		cards = await Promise.all(
			d.players.map(async (p) => {
				const url = `${location.origin}/join/${p.token}`;
				return { realName: p.realName, agentCode: p.agentCode, url, qr: await QRCode.toDataURL(url, { margin: 1, width: 360 }) };
			})
		);
	});
</script>

<div class="toolbar">
	<button onclick={() => window.print()}>Tisknout</button>
	<span class="muted">Každá kartička patří do zalepené obálky se jménem hráče.</span>
</div>

<div class="sheet">
	{#each cards as c (c.url)}
		<article class="card-print">
			<header>
				<span class="stamp">Přísně tajné</span>
				<span class="event">{eventName}</span>
			</header>
			<img src={c.qr} alt="QR" />
			<p class="lead">Naskenujte fotoaparátem mobilu.</p>
			<ol>
				<li>Otevřete odkaz v prohlížeči.</li>
				<li>iPhone: Sdílet → Přidat na plochu. Android: povolte notifikace.</li>
				<li>Nikomu kartičku neukazujte. Ústředí vás sleduje.</li>
			</ol>
			<footer>
				<!-- In the traitors game nothing printed may tie a person to an agent. -->
				{#if traitors}<span>Vstupenka do hry</span>{:else}<span>Agentní kód: <strong class="mono">{c.agentCode}</strong></span>{/if}
				<span class="name">{c.realName}</span>
			</footer>
		</article>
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
		gap: 12px;
		align-items: center;
	}
	.sheet {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(88mm, 1fr));
		gap: 6mm;
		padding: 0 16px 16px;
	}
	.card-print {
		border: 1px dashed #999;
		padding: 5mm;
		break-inside: avoid;
		color: #111;
		font-size: 11pt;
	}
	header {
		display: flex;
		justify-content: space-between;
		align-items: center;
	}
	.event {
		font-weight: 700;
	}
	img {
		display: block;
		width: 45mm;
		height: 45mm;
		margin: 4mm auto;
	}
	.lead {
		text-align: center;
		font-weight: 600;
		margin: 0;
	}
	ol {
		padding-left: 18px;
		font-size: 9pt;
	}
	footer {
		display: flex;
		justify-content: space-between;
		font-size: 9pt;
	}
	.name {
		color: #666;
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
