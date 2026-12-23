export const isIOS = () =>
  /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1);

/** True when Breeze runs as an installed app instead of a browser tab. */
export const isInstalled = () =>
  (navigator as Navigator & { standalone?: boolean }).standalone === true || window.matchMedia('(display-mode: standalone)').matches;

export function deviceName(ua = navigator.userAgent, touch = navigator.maxTouchPoints): string {
  if (ua.includes('iPhone')) return 'iPhone';
  if (ua.includes('iPad') || (ua.includes('Macintosh') && touch > 1)) return 'iPad';
  const system = /Android/.test(ua)
    ? 'Android'
    : /Windows/.test(ua)
      ? 'Windows'
      : /Macintosh/.test(ua)
        ? 'Mac'
        : /Linux/.test(ua)
          ? 'Linux'
          : '';
  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /Firefox\//.test(ua)
      ? 'Firefox'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Safari\//.test(ua)
          ? 'Safari'
          : 'Browser';
  return system ? `${browser} on ${system}` : browser;
}

/** Keeps the message box above the iOS keyboard, which covers the page instead of resizing it. */
export function followKeyboard() {
  const view = window.visualViewport;
  if (!view || !isIOS()) return;
  const root = document.documentElement;
  const fit = () => {
    const open = root.clientHeight - view.height > 100 && view.scale === 1;
    root.classList.toggle('keyboard', open);
    root.style.setProperty('--app-height', open ? `${view.height}px` : '100dvh');
    if (open) window.scrollTo(0, 0);
  };
  view.addEventListener('resize', fit);
  view.addEventListener('scroll', fit);
}
