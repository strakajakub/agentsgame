<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { t } from '$lib/i18n.svelte';

	let checking = $state(true);

	onMount(async () => {
		try {
			await api('/me');
			goto('/app', { replaceState: true });
		} catch {
			checking = false;
		}
	});
</script>

<main class="page">
	{#if !checking}
		<div class="card" style="margin-top: 20vh; text-align: center">
			<p><span class="stamp">Top secret</span></p>
			<h1>{t('home.title')}</h1>
			<p class="muted">{t('home.text')}</p>
		</div>
	{/if}
</main>
