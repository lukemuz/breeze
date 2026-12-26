import { clearWork } from './drafts';
// Where the UI finds breezed and its token, in priority order:
//  1. A link like http://127.0.0.1:8787/#token=... (printed by breezed) puts
//     the token in the URL fragment, which is never sent to the server. We
//     save it and strip it from the address bar.
//  2. Whatever was saved in localStorage last time.

/** A one-time code from another device, carried by the QR code. */
export const phoneCode = () => new URLSearchParams(window.location.hash.slice(1)).get('phone') ?? '';

const LS_SERVER_URL = 'breeze.server_url';
const LS_TOKEN = 'breeze.token';
const DEFAULT_URL = 'http://127.0.0.1:8787';

export interface Connection {
  url: string;
  token: string;
}

function clean(url: string): string {
  return url.trim().replace(/\/+$/, '');
}

function defaultUrl(): string {
  const { protocol, host } = window.location;
  const isDev = host === 'localhost:5173' || host === '127.0.0.1:5173';
  if ((protocol === 'http:' || protocol === 'https:') && !isDev) {
    return `${protocol}//${host}`;
  }
  return DEFAULT_URL;
}

export function resolveConnection(): Connection {
  const hash = new URLSearchParams(window.location.hash.replace(/^#/, ''));
  const hashToken = hash.get('token');
  if (hashToken) {
    const url = clean(hash.get('url') || localStorage.getItem(LS_SERVER_URL) || defaultUrl());
    saveConnection(url, hashToken);
    history.replaceState(null, '', window.location.pathname + window.location.search);
    return { url, token: hashToken };
  }

  const savedUrl = localStorage.getItem(LS_SERVER_URL);
  return {
    url: savedUrl ? clean(savedUrl) : defaultUrl(),
    token: localStorage.getItem(LS_TOKEN) ?? '',
  };
}

export function saveConnection(url: string, token: string): void {
  const u = clean(url);
  const old = localStorage.getItem(LS_TOKEN);
  if (old && old !== token.trim()) {
    clearWork(localStorage.getItem(LS_SERVER_URL) || defaultUrl());
    localStorage.removeItem('breeze.push_id');
    void window.caches?.delete('breeze-open');
  }
  if (u) localStorage.setItem(LS_SERVER_URL, u);
  else localStorage.removeItem(LS_SERVER_URL);
  if (token.trim()) localStorage.setItem(LS_TOKEN, token.trim());
  else localStorage.removeItem(LS_TOKEN);
}
