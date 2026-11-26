import { api } from './api';

export function pushSupported(): boolean {
	return 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;
}

export function isIOS(): boolean {
	return /iPad|iPhone|iPod/.test(navigator.userAgent);
}

export function isStandalone(): boolean {
	return window.matchMedia('(display-mode: standalone)').matches || (navigator as any).standalone === true;
}

function urlBase64ToUint8Array(base64: string): Uint8Array {
	const padding = '='.repeat((4 - (base64.length % 4)) % 4);
	const raw = atob((base64 + padding).replace(/-/g, '+').replace(/_/g, '/'));
	return Uint8Array.from([...raw].map((c) => c.charCodeAt(0)));
}

export async function registerSW(): Promise<ServiceWorkerRegistration | null> {
	if (!('serviceWorker' in navigator)) return null;
	try {
		return await navigator.serviceWorker.register('/sw.js', { scope: '/' });
	} catch {
		return null;
	}
}

export async function pushEnabled(): Promise<boolean> {
	if (!pushSupported() || Notification.permission !== 'granted') return false;
	const reg = await navigator.serviceWorker.getRegistration();
	return !!(await reg?.pushManager.getSubscription());
}

export async function enablePush(): Promise<boolean> {
	if (!pushSupported()) return false;
	const permission = await Notification.requestPermission();
	if (permission !== 'granted') return false;
	const reg = (await registerSW()) ?? (await navigator.serviceWorker.ready);
	const { key } = await api<{ key: string }>('/push/key');
	let sub = await reg.pushManager.getSubscription();
	if (!sub) {
		sub = await reg.pushManager.subscribe({
			userVisibleOnly: true,
			applicationServerKey: urlBase64ToUint8Array(key) as BufferSource
		});
	}
	await api('/push/subscribe', sub.toJSON());
	return true;
}
