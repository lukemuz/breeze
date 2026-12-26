import { useCallback, useEffect, useState } from 'react';
import App from './App';
import { AddToHomeScreen, SignIn } from './components/SignIn';
import { type Connection, phoneCode, resolveConnection, saveConnection } from './lib/connection';
import { isInstalled, isIOS } from './lib/device';

/** Decides between signing in, installing on a phone and the app itself. */
export default function Root() {
  const [code, clearCode] = useState(phoneCode);
  const [connection, setConnection] = useState<Connection>(resolveConnection);
  const [install, setInstall] = useState(() => !!code && isIOS() && !isInstalled());
  const connect = useCallback((next: Connection) => {
    clearCode('');
    saveConnection(next.url, next.token);
    if (phoneCode()) history.replaceState(null, '', window.location.pathname + window.location.search);
    setConnection(next);
  }, []);
  // A sign-in link opened in this tab changes only the hash, which loads nothing.
  useEffect(() => {
    const link = () => /^#(phone|token|launch)=/.test(window.location.hash) && window.location.reload();
    window.addEventListener('hashchange', link);
    return () => window.removeEventListener('hashchange', link);
  }, []);
  if (install) return <AddToHomeScreen code={code} onSkip={() => setInstall(false)} />;
  if (!connection.token) return <SignIn connection={connection} code={code} onToken={(token) => connect({ ...connection, token })} />;
  return <App key={connection.url + connection.token} connection={connection} setConnection={connect} />;
}
