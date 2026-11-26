<script module lang="ts">
	export interface PublicMessage {
		id: number;
		signature: 'anon' | 'agent' | 'faction' | 'chief' | 'hq' | 'guest';
		factionId?: number;
		agentName?: string;
		body: string;
		at: number;
		pending?: boolean;
		mine?: boolean;
	}
</script>

<script lang="ts">
	import { t, factionName, clock, countdown, type FactionInfo } from '$lib/i18n.svelte';

	let {
		messages,
		factions,
		now,
		big = false
	}: { messages: PublicMessage[]; factions: FactionInfo[]; now: number; big?: boolean } = $props();

	function from(m: PublicMessage): string {
		const f = factions.find((x) => x.id === m.factionId);
		switch (m.signature) {
			case 'agent':
				return m.agentName ?? '?';
			case 'faction':
				return t('pub.from.faction', { faction: factionName(f) });
			case 'chief':
				return t('pub.from.chief', { faction: factionName(f) });
			case 'hq':
				return t('pub.from.hq');
			case 'guest':
				return t('pub.from.guest');
			default:
				return t('pub.from.anon');
		}
	}
</script>

{#if messages.length === 0}
	<p class="muted">{t('pub.empty')}</p>
{:else}
	<ul class="list" class:big>
		{#each messages as m (m.id)}
			<li class="msg" class:pending={m.pending} class:hq={m.signature === 'hq'}>
				<div>
					<span class="from">{from(m)}</span>
					{#if m.signature === 'chief'}<span class="badge gold">✓</span>{/if}
					{#if m.pending}
						<span class="time">{t('pub.pending', { time: countdown(m.at - now) })}</span>
					{:else}
						<span class="time">{clock(m.at)}</span>
					{/if}
				</div>
				<div class="body">{m.body}</div>
			</li>
		{/each}
	</ul>
{/if}

<style>
	.big .body {
		font-size: 1.6rem;
	}
	.big .from {
		font-size: 1.1rem;
	}
	.hq .from {
		color: var(--red);
	}
</style>
