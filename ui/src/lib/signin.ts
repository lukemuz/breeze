export const manageUsage = 'https://chatgpt.com/settings/usage';
export const googleSetup = 'https://developers.google.com/workspace/guides/configure-mcp-servers';
export function openSignIn(link: string) {
  const u = new URL(link);
  if (
    (link !== googleSetup &&
      link !== manageUsage &&
      ![
        'https://auth.openai.com/api/accounts/authorize',
        'https://accounts.google.com/o/oauth2/v2/auth',
        'https://github.com/login/oauth/authorize',
      ].includes(u.origin + u.pathname)) ||
    u.username ||
    u.password
  )
    throw new Error('Invalid sign-in destination');
  const desktop = (window as Window & { __TAURI_INTERNALS__?: { invoke: (command: string, args: { url: string }) => Promise<void> } })
    .__TAURI_INTERNALS__;
  if (desktop) return desktop.invoke('open_sign_in', { url: link });
  window.open(link, '_blank', 'noopener,noreferrer');
}
