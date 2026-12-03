const CACHE = 'quantify-shell-v1';
const SHELL = ['/', '/offline.html'];

self.addEventListener('install', (event) => {
	event.waitUntil(
		caches
			.open(CACHE)
			.then((cache) => cache.addAll(SHELL))
			.then(() => self.skipWaiting())
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		caches
			.keys()
			.then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key))))
			.then(() => self.clients.claim())
	);
});

self.addEventListener('fetch', (event) => {
	const request = event.request;
	if (request.method !== 'GET') return;
	const url = new URL(request.url);

	// Cache the small read surface the POS needs to render after an offline
	// reload. Authenticated mutations are never cached.
	const cacheableAPI =
		url.pathname === '/api/v1/sales/products' ||
		url.pathname === '/api/v1/features' ||
		url.pathname === '/api/v1/settings/configurations';
	if (cacheableAPI) {
		event.respondWith(
			fetch(request)
				.then((response) => {
					if (response.ok) {
						const copy = response.clone();
						caches.open(CACHE).then((cache) => cache.put(request, copy));
					}
					return response;
				})
				.catch(() => caches.match(request))
		);
		return;
	}

	if (url.origin !== self.location.origin) return;

	if (request.mode === 'navigate') {
		event.respondWith(
			fetch(request)
				.then((response) => {
					const copy = response.clone();
					caches.open(CACHE).then((cache) => cache.put(request, copy));
					return response;
				})
				.catch(async () => (await caches.match(request)) || (await caches.match('/offline.html')))
		);
		return;
	}

	if (url.pathname.startsWith('/_app/') || /\.(js|css|woff2?|png|svg|webp)$/.test(url.pathname)) {
		event.respondWith(
			caches.match(request).then(
				(cached) =>
					cached ||
					fetch(request).then((response) => {
						const copy = response.clone();
						caches.open(CACHE).then((cache) => cache.put(request, copy));
						return response;
					})
			)
		);
	}
});
