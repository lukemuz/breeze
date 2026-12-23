// Shows Breeze's notifications while the app is closed. It caches no pages.
self.addEventListener('push', (event) => {
  let message = {};
  try {
    message = event.data.json();
  } catch {
    // iOS requires every push to show something.
  }
  event.waitUntil(
    self.registration.showNotification(message.title || 'Breeze', {
      body: message.body || '',
      icon: '/icon-192.png',
      tag: message.path || undefined,
      data: { path: message.path || '/' },
    }),
  );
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
