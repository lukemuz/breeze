// Give immediate feedback in Settings. The daemon also validates every send.
export function isSelfHostedTopic(value: string): boolean {
  const authority = /^https?:\/\/([^/?#]+)/i.exec(value.trim())?.[1];
  if (!authority || /[^\x21-\x7e]|[@%\\]/.test(authority)) return false;
  try {
    const url = new URL(value);
    const host = url.hostname.replace(/\.+$/, '');
    return (
      !!host &&
      host !== 'ntfy.sh' &&
      !host.endsWith('.ntfy.sh') &&
      url.pathname.replace(/\/+$/, '') !== ''
    );
  } catch {
    return false;
  }
}
