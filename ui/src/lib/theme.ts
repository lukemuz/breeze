import { useSyncExternalStore } from 'react';

export type Theme = 'system' | 'light' | 'dark';

const KEY = 'breeze.theme';
const changed = new EventTarget();
const light = window.matchMedia('(prefers-color-scheme: light)');

export function theme(): Theme {
  const saved = localStorage.getItem(KEY);
  return saved === 'light' || saved === 'dark' ? saved : 'system';
}

/** What the setting means on this device right now. */
export function shownTheme(): 'light' | 'dark' {
  const chosen = theme();
  return chosen === 'system' ? (light.matches ? 'light' : 'dark') : chosen;
}

/** Applies the setting. index.html does the same before the first paint. */
function apply() {
  const root = document.documentElement;
  if (theme() === 'system') delete root.dataset.theme;
  else root.dataset.theme = theme();
  const bar = getComputedStyle(document.body).backgroundColor;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', bar);
  changed.dispatchEvent(new Event('change'));
}

export function setTheme(next: Theme) {
  if (next === 'system') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, next);
  apply();
}

/** Follows the device and other open tabs. */
export function watchTheme() {
  light.addEventListener('change', apply);
  window.addEventListener('storage', (e) => e.key === KEY && apply());
  apply();
}

function subscribe(listener: () => void) {
  changed.addEventListener('change', listener);
  return () => changed.removeEventListener('change', listener);
}
export const useTheme = () => useSyncExternalStore(subscribe, theme);
export const useShownTheme = () => useSyncExternalStore(subscribe, shownTheme);
