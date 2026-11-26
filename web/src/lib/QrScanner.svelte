<script lang="ts">
	import { onMount } from 'svelte';
	import jsQR from 'jsqr';
	import { t } from '$lib/i18n.svelte';

	// In-app scanner: works also in an iPhone home-screen app, where the system camera
	// would open links in Safari instead of the app.
	let { onCode, onClose }: { onCode: (code: string) => void; onClose: () => void } = $props();

	let video: HTMLVideoElement;
	let canvas: HTMLCanvasElement;
	let noCamera = $state(false);
	let manual = $state('');

	onMount(() => {
		let stream: MediaStream | null = null;
		let raf = 0;
		let done = false;

		const tick = () => {
			if (done) return;
			if (video.readyState === video.HAVE_ENOUGH_DATA) {
				const w = video.videoWidth;
				const h = video.videoHeight;
				canvas.width = w;
				canvas.height = h;
				const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
				ctx.drawImage(video, 0, 0, w, h);
				const img = ctx.getImageData(0, 0, w, h);
				const found = jsQR(img.data, w, h, { inversionAttempts: 'dontInvert' });
				if (found?.data) {
					done = true;
					navigator.vibrate?.(60);
					onCode(found.data);
					return;
				}
			}
			raf = requestAnimationFrame(tick);
		};

		navigator.mediaDevices
			?.getUserMedia({ video: { facingMode: 'environment' }, audio: false })
			.then((s) => {
				stream = s;
				video.srcObject = s;
				video.setAttribute('playsinline', 'true');
				video.play();
				raf = requestAnimationFrame(tick);
			})
			.catch(() => (noCamera = true));
		if (!navigator.mediaDevices) noCamera = true;

		return () => {
			done = true;
			cancelAnimationFrame(raf);
			stream?.getTracks().forEach((tr) => tr.stop());
		};
	});
</script>

<div class="scanner">
	{#if noCamera}
		<p class="muted">{t('scan.noCamera')}</p>
	{/if}
	<!-- svelte-ignore a11y_media_has_caption -->
	<video bind:this={video} muted playsinline class:hidden={noCamera}></video>
	<canvas bind:this={canvas} hidden></canvas>
	<label for="manual">{t('scan.manual')}</label>
	<div class="row">
		<input id="manual" class="grow mono" style="width: auto" bind:value={manual} autocapitalize="characters" />
		<button disabled={!manual.trim()} onclick={() => onCode(manual)}>{t('scan.submit')}</button>
	</div>
	<button class="ghost" style="margin-top: 10px" onclick={onClose}>{t('scan.close')}</button>
</div>

<style>
	video {
		width: 100%;
		aspect-ratio: 1;
		object-fit: cover;
		border-radius: var(--radius);
		border: 2px solid var(--gold);
		background: #000;
	}
	.hidden {
		display: none;
	}
</style>
