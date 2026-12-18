// Bulto's service worker caches only Vite's content-hashed assets. Pages and
// Inertia responses always go to the network: they carry a per-request CSRF
// token, Inertia's asset version, and on /c/{token} confidential prices that
// must disappear from the buyer's device as soon as a link is revoked.
//
// To retire this worker, replace this file with one that calls
// self.registration.unregister() and deletes every "bulto-" cache.

const ASSETS_CACHE = 'bulto-assets-v1';
const OFFLINE_CACHE = 'bulto-offline-v1';
const OFFLINE_URL = '/offline.html';
// One build emits ~45 files; this keeps the current build and the one before it.
const MAX_ASSETS = 120;

self.addEventListener('install', (event) => {
    event.waitUntil(
        caches
            .open(OFFLINE_CACHE)
            .then((cache) => cache.add(new Request(OFFLINE_URL, { cache: 'reload' })))
            .then(() => self.skipWaiting()),
    );
});

self.addEventListener('activate', (event) => {
    event.waitUntil(
        (async () => {
            const keep = new Set([ASSETS_CACHE, OFFLINE_CACHE]);
            const names = await caches.keys();
            await Promise.all(
                names.filter((name) => name.startsWith('bulto-') && !keep.has(name)).map((name) => caches.delete(name)),
            );
            await self.registration.navigationPreload?.enable();
            await self.clients.claim();
        })(),
    );
});

self.addEventListener('fetch', (event) => {
    const { request } = event;
    if (request.method !== 'GET') return;

    const url = new URL(request.url);
    if (url.origin !== self.location.origin) return;

    if (url.pathname.startsWith('/build/assets/')) {
        event.respondWith(cachedAsset(event));
    } else if (request.mode === 'navigate') {
        event.respondWith(navigation(event));
    }
});

async function cachedAsset(event) {
    const cache = await caches.open(ASSETS_CACHE);
    const cached = await cache.match(event.request);
    if (cached) return cached;

    const response = await fetch(event.request);
    if (response.ok && response.type === 'basic') {
        event.waitUntil(cache.put(event.request, response.clone()).then(() => trim(cache)));
    }
    return response;
}

async function trim(cache) {
    const keys = await cache.keys();
    await Promise.all(keys.slice(0, Math.max(0, keys.length - MAX_ASSETS)).map((key) => cache.delete(key)));
}

async function navigation(event) {
    try {
        const preloaded = await event.preloadResponse;
        if (preloaded) return preloaded;
        return await fetch(event.request);
    } catch {
        return (await caches.match(OFFLINE_URL, { cacheName: OFFLINE_CACHE })) ?? Response.error();
    }
}
