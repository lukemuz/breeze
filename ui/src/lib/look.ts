import { useSyncExternalStore } from 'react';

/** The unified studio screens (default), or the classic layout from earlier versions. */
export type Look = 'studio' | 'classic';

export const LOOK = 'breeze.screens';
export const changed = new EventTarget();

export function look(): Look {
  return localStorage.getItem(LOOK) === 'classic' ? 'classic' : 'studio';
}

const subscribe = (listener: () => void) => {
  changed.addEventListener('change', listener);
  return () => changed.removeEventListener('change', listener);
};
export const useLook = () => useSyncExternalStore(subscribe, look);
export const useCalm = () => useLook() !== 'classic';
