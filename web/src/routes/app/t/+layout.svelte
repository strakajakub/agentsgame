<script lang="ts">
	import { onMount } from 'svelte';
	import { onTopic } from '$lib/live';
	import { loadTr, loadPolls } from '$lib/traitors.svelte';

	let { children } = $props();

	onMount(() => {
		loadTr();
		loadPolls();
		return onTopic((topic) => {
			if (topic === 'tr' || topic === 'me' || topic === 'event' || topic === 'reconnect') loadTr();
			if (topic === 'tr' || topic === 'poll' || topic === 'me' || topic === 'reconnect') loadPolls();
		});
	});
</script>

{@render children()}
