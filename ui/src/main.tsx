/// <reference types="vite/client" />
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import Root from './Root';
import { saveConnection } from './lib/connection';
import { followKeyboard } from './lib/device';
import { watchTheme } from './lib/theme';

if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  void navigator.serviceWorker.register('/sw.js').catch(() => {});
}
followKeyboard();
watchTheme();

// Redeem before StrictMode mounts the app. Each launcher ticket works once.
const root = createRoot(document.getElementById('root')!);
async function start() {
  const ticket = new URLSearchParams(location.hash.slice(1)).get('launch');
  if (ticket) {
    history.replaceState(null, '', location.pathname + location.search);
    try {
      const response = await fetch('/api/desktop/launch', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ticket }),
        redirect: 'error',
      });
      if (!response.ok) throw Error();
      saveConnection(location.origin, (await response.json()).token);
    } catch {
      root.render(
        <main className="grid h-full place-items-center bg-page p-6 text-ink">
          This shortcut expired. Open the Breeze app again to sign in.
        </main>,
      );
      return;
    }
  }
  root.render(
    <StrictMode>
      <Root />
    </StrictMode>,
  );
}
void start();
