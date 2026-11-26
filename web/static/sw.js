// Service worker: Web Push notifications. Kept minimal on purpose (no offline caching of game data).

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('push', (event) => {
	let data = { title: 'Ústředí', body: '', url: '/app' };
	try {
		data = { ...data, ...event.data.json() };
	} catch {
		/* plain payload */
	}
	event.waitUntil(
		self.registration.showNotification(data.title, {
			body: data.body,
			icon: '/icon.svg',
			badge: '/icon.svg',
			data: { url: data.url },
			vibrate: [80, 40, 80]
		})
	);
});

self.addEventListener('notificationclick', (event) => {
	event.notification.close();
	const url = event.notification.data?.url || '/app';
	event.waitUntil(
		self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((wins) => {
			for (const w of wins) {
				if ('focus' in w) {
					w.navigate(url);
					return w.focus();
				}
			}
			return self.clients.openWindow(url);
		})
	);
});
