// Vite injects the hashed assets at build time. Cache only the static shell.
// API requests, credentials, sign-in URLs and conversation data stay out.
const shell = 'breeze-shell-' + assets.join(',');
self.addEventListener('install', (event) => {
  event.waitUntil(
    (async () => {
      const cache = await caches.open(shell);
      await cache.addAll(['/', '/manifest.webmanifest', '/icon.svg', ...assets]);
      await self.skipWaiting();
    })(),
  );
});
self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      for (const name of await caches.keys()) {
        if (name.startsWith('breeze-shell-') && name !== shell) await caches.delete(name);
      }
      await self.clients.claim();
    })(),
  );
});
self.addEventListener('fetch', (event) => {
  const req = event.request;
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== self.location.origin || req.headers.has('authorization')) return;
  if (req.mode === 'navigate' && url.pathname === '/') {
    event.respondWith(
      fetch(req)
        .then((res) => {
          if (res.status >= 500) throw new Error('offline');
          return res;
        })
        .catch(() => caches.open(shell).then((cache) => cache.match('/'))),
    );
  } else if (!url.search && (assets.includes(url.pathname) || ['/manifest.webmanifest', '/icon.svg'].includes(url.pathname))) {
    event.respondWith(caches.open(shell).then(async (cache) => (await cache.match(req)) || fetch(req)));
  }
});

self.addEventListener('push', (event) => {
  let message = {};
  try {
    message = event.data.json();
  } catch {
    // iOS requires every push to show something.
  }
  const shown = self.registration.showNotification(message.title || 'Breeze', {
    body: message.body || '',
    icon: '/icon-192.png',
    tag: message.path || undefined,
    data: { path: message.path || '/' },
  });
  // The number on the app icon. Not every browser has one.
  const badge = message.unread && self.navigator.setAppBadge?.(message.unread).catch(() => {});
  event.waitUntil(Promise.all([shown, badge]));
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const path = event.notification.data?.path || '/';
  event.waitUntil(
    (async () => {
      // A suspended app can miss a message, so it also looks here on return.
      const cache = await caches.open('breeze-open');
      await cache.put('/opened', new Response(path));
      const [app] = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
      if (!app) return self.clients.openWindow(path);
      app.postMessage('opened');
      return app.focus();
    })(),
  );
});
