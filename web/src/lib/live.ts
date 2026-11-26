// Live updates: the server only sends topic names, pages refetch what they need.

type Listener = (topic: string) => void;

export function connectLive(onTopic: Listener, eventId?: number): () => void {
	let ws: WebSocket | null = null;
	let closed = false;
	let retry = 1000;
	let timer: ReturnType<typeof setTimeout> | undefined;

	const open = () => {
		const proto = location.protocol === 'https:' ? 'wss' : 'ws';
		const q = eventId ? `?event=${eventId}` : '';
		ws = new WebSocket(`${proto}://${location.host}/ws${q}`);
		ws.onopen = () => {
			retry = 1000;
			onTopic('reconnect');
		};
		ws.onmessage = (e) => {
			try {
				const { t } = JSON.parse(e.data);
				if (t && t !== 'ping') onTopic(t);
			} catch {
				/* ignore */
			}
		};
		ws.onclose = () => {
			if (closed) return;
			timer = setTimeout(open, retry);
			retry = Math.min(retry * 2, 15000);
		};
	};
	open();

	const onVisible = () => {
		if (document.visibilityState === 'visible') onTopic('reconnect');
	};
	document.addEventListener('visibilitychange', onVisible);

	return () => {
		closed = true;
		clearTimeout(timer);
		document.removeEventListener('visibilitychange', onVisible);
		ws?.close();
	};
}

// A tiny in-page bus so pages can react to topics received by the app layout.
const listeners = new Set<Listener>();
export function onTopic(fn: Listener): () => void {
	listeners.add(fn);
	return () => listeners.delete(fn);
}
export function emitTopic(topic: string) {
	for (const fn of listeners) fn(topic);
}
