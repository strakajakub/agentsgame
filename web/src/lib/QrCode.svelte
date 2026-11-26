<script lang="ts">
	// Shows a QR code for a scannable code (identity card, forgery …) as https://host/q/CODE,
	// so that a phone camera opens the in-app scanner flow too.
	import QRCode from 'qrcode';

	let { code, label = '' }: { code: string; label?: string } = $props();
	let src = $state('');

	$effect(() => {
		const url = `${location.origin}/q/${code}`;
		QRCode.toDataURL(url, { margin: 1, width: 280 }).then((d: string) => (src = d));
	});
</script>

<div class="qr">
	{#if src}<img {src} alt={code} />{/if}
	{#if label}<div class="label">{label}</div>{/if}
</div>

<style>
	.qr {
		margin: 12px auto;
		text-align: center;
	}
	img {
		width: min(280px, 80vw);
		background: #fff;
		padding: 8px;
		border-radius: 8px;
	}
	.label {
		margin-top: 6px;
		font-weight: 600;
	}
</style>
