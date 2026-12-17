// Where the UI finds breezed and its token, in priority order:
//  1. The desktop shell injects window.__BREEZE_CONNECTION__ into the main
//     frame only (never into artifact iframes).
//  2. A link like http://127.0.0.1:8787/#token=... (printed by breezed) puts
//     the token in the URL fragment, which is never sent to the server. We
//     save it and strip it from the address bar.
//  3. Whatever was saved in localStorage last time.

const LS_SERVER_URL = 'breeze.server_url';
const LS_TOKEN = 'breeze.token';
const DEFAULT_URL = 'http://127.0.0.1:8787';

declare global {
  interface Window {
    __BREEZE_CONNECTION__?: { url?: string; token?: string };
  }
}

export interface Connection {
  url: string;
  token: string;
  /** True when the desktop shell supplied the connection; the UI then hides the manual form. */
  managed: boolean;
}

function clean(url: string): string {
  return url.trim().replace(/\/+$/, '');
}

function defaultUrl(): string {
  const { protocol, host } = window.location;
  const isDevOrShell =
    host.endsWith('tauri.localhost') || host === 'localhost:5173' || host === '127.0.0.1:5173';
  if ((protocol === 'http:' || protocol === 'https:') && !isDevOrShell) {
    return `${protocol}//${host}`;
  }
  return DEFAULT_URL;
}

export function resolveConnection(): Connection {
  const injected = window.__BREEZE_CONNECTION__;
  if (injected?.token) {
    return { url: clean(injected.url || DEFAULT_URL), token: injected.token, managed: true };
  }

  const hash = new URLSearchParams(window.location.hash.replace(/^#/, ''));
  const hashToken = hash.get('token');
  if (hashToken) {
    const url = clean(hash.get('url') || localStorage.getItem(LS_SERVER_URL) || defaultUrl());
    saveConnection(url, hashToken);
    history.replaceState(null, '', window.location.pathname + window.location.search);
    return { url, token: hashToken, managed: false };
  }

  const savedUrl = localStorage.getItem(LS_SERVER_URL);
  return {
    url: savedUrl ? clean(savedUrl) : defaultUrl(),
    token: localStorage.getItem(LS_TOKEN) ?? '',
    managed: false,
  };
}

export function saveConnection(url: string, token: string): void {
  const u = clean(url);
  if (u) localStorage.setItem(LS_SERVER_URL, u);
  else localStorage.removeItem(LS_SERVER_URL);
  if (token.trim()) localStorage.setItem(LS_TOKEN, token.trim());
  else localStorage.removeItem(LS_TOKEN);
}
