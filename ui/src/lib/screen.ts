import { useSyncExternalStore } from 'react';

const wide = window.matchMedia('(min-width: 64rem)');
const watch = (changed: () => void) => {
  wide.addEventListener('change', changed);
  return () => wide.removeEventListener('change', changed);
};

/** Whether an artifact fits beside the chat. Matches the lg: classes. */
export const isWide = () => wide.matches;
export const useWide = () => useSyncExternalStore(watch, isWide);

/** Hands the user a file. A phone offers its share sheet, where Save to Files is. */
export async function saveFile(name: string, text: string, type: string) {
  const file = new File([text], name, { type });
  if (window.matchMedia('(pointer: coarse)').matches && navigator.canShare?.({ files: [file] })) {
    try {
      await navigator.share({ files: [file] });
      return;
    } catch (err) {
      if ((err as Error).name === 'AbortError') return;
    }
  }
  const a = document.createElement('a');
  a.href = URL.createObjectURL(file);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
}
