<script lang="ts">
	// QR codes encode https://host/q/CODE so that a phone camera also works:
	// it opens this page, which hands the code to the in-app scanner flow.
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	onMount(() => goto(`/app/actions?code=${encodeURIComponent(page.params.code ?? '')}`, { replaceState: true }));
</script>
