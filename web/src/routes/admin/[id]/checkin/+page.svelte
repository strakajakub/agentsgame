<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import QRCode from 'qrcode';
	import { api } from '$lib/api';
	import { connectLive } from '$lib/live';

	// Check-in on the organizer's screen: one entry QR at a time, so nobody has to print name tags.
	interface P {
		id: number;
		realName: string;
		token: string;
		joined: boolean;
	}

	const id = Number(page.params.id);
	let eventName = $state('');
	let players = $state<P[]>([]);
	let current = $state<number | null>(null);
	let qr = $state('');
	let error = $state('');

	const sorted = $derived([...players].sort((a, b) => a.realName.localeCompare(b.realName, 'cs')));
	const selected = $derived(players.find((p) => p.id === current) ?? null);
	const joined = $derived(players.filter((p) => p.joined).length);

	async function load() {
		try {
			const d = await api<{ event: { name: string }; players: P[] }>(`/admin/events/${id}/traitors`);
			eventName = d.event.name;
			players = d.players;
			error = '';
		} catch (e: any) {
			error = String(e?.message ?? e);
		}
	}

	// The entry code is a player's key to the game: it is on screen only while he is logging in.
	// Once he is in, it disappears; showing it again (lost phone) takes an explicit click.
	let again = $state(false);
	async function pick(p: P | null, reshow = false) {
		current = p?.id ?? null;
		again = reshow;
		qr = '';
		if (!p) return;
		const img = await QRCode.toDataURL(`${location.origin}/join/${p.token}`, { margin: 2, width: 640 });
		if (current === p.id) qr = img;
	}
	const visible = $derived(!!selected && !!qr && (!selected.joined || again));

	// The next player in the alphabet who has not logged in yet.
	function next() {
		const list = sorted;
		const from = list.findIndex((p) => p.id === current);
		for (let i = 1; i <= list.length; i++) {
			const p = list[(from + i) % list.length];
			if (!p.joined) return pick(p);
		}
		return pick(null);
	}

	onMount(() => {
		load();
		const stop = connectLive(() => load(), id);
		const timer = setInterval(load, 5000);
		return () => {
			stop();
			clearInterval(timer);
		};
	});
</script>

<main class="checkin">
	<aside>
		<p><a href={`/admin/${id}/traitors`}>← Řídicí stránka</a></p>
		<h1>{eventName}</h1>
		<p class="count">Přihlášeno <b>{joined}</b> z {players.length}</p>
		<ul>
			{#each sorted as p (p.id)}
				<li>
					<button class="name" class:on={p.id === current} class:done={p.joined} onclick={() => pick(p)}>
						<span>{p.realName}</span><span>{p.joined ? '✓' : ''}</span>
					</button>
				</li>
			{/each}
		</ul>
		{#if error}<p class="error">{error}</p>{/if}
	</aside>

	<section>
		{#if selected}
			<h2>{selected.realName}</h2>
			{#if selected.joined && !again}
				<p class="ok">✓ Přihlášeno</p>
				<p class="muted">Kód je skrytý. Zobrazte ho znovu, jen když hráč potřebuje přihlásit jiný telefon.</p>
			{:else}
				<p class="lead">Naskenuj fotoaparátem telefonu a stránku nech otevřenou.</p>
			{/if}
			{#if visible}<img src={qr} alt="QR" />{/if}
			<div class="row">
				{#if selected.joined && !again}
					<button class="ghost" onclick={() => pick(selected, true)}>Zobrazit kód znovu</button>
				{:else}
					<button class="ghost" onclick={() => pick(null)}>Skrýt</button>
				{/if}
				<button onclick={next}>Další nepřihlášený →</button>
			</div>
			<p class="muted">Kód patří jen tomuto hráči. Než přijde další, přepněte nebo kód skryjte.</p>
		{:else}
			<h2>Přihlášení do hry</h2>
			<p class="lead">Vyberte vlevo jméno hráče, který právě stojí u obrazovky. Zobrazí se jeho vstupní QR kód.</p>
			<button onclick={next}>Začít od prvního nepřihlášeného →</button>
			<p class="muted">Kódy se zobrazují po jednom, aby si nikdo nenaskenoval cizí. Kdo o telefon nebo přihlášení přijde, naskenuje svůj kód znovu.</p>
		{/if}
	</section>
</main>

<style>
	.checkin {
		display: grid;
		grid-template-columns: 300px 1fr;
		gap: 24px;
		min-height: 100vh;
		padding: 20px;
	}
	aside ul {
		list-style: none;
		padding: 0;
		margin: 0;
		max-height: calc(100vh - 190px);
		overflow: auto;
	}
	.count {
		font-size: 1.2rem;
	}
	.name {
		width: 100%;
		display: flex;
		justify-content: space-between;
		margin: 3px 0;
		padding: 9px 12px;
		background: transparent;
		border: 1px solid var(--line);
		color: inherit;
		font-size: 1.05rem;
		text-align: left;
	}
	.name.done {
		opacity: 0.55;
	}
	.name.on {
		border-color: var(--accent, #d9b648);
		opacity: 1;
	}
	section {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 14px;
		text-align: center;
	}
	section h2 {
		font-size: 3rem;
		margin: 0;
	}
	.lead {
		font-size: 1.4rem;
		max-width: 640px;
	}
	.ok {
		font-size: 1.6rem;
		color: #6fcf6f;
	}
	img {
		width: min(56vh, 560px);
		height: auto;
		background: #fff;
		border-radius: 12px;
	}
</style>
