<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { t } from '$lib/i18n.svelte';

	let failed = $state(false);

	onMount(async () => {
		try {
			await api('/login', { token: page.params.token });
			goto('/app', { replaceState: true });
		} catch {
			failed = true;
		}
	});
</script>

<main class="page">
	<div class="card" style="margin-top: 20vh; text-align: center">
		{#if failed}
			<p><span class="stamp">Access denied</span></p>
			<p>{t('join.bad')}</p>
		{:else}
			<p class="muted">{t('join.working')}</p>
		{/if}
	</div>
</main>
