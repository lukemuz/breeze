import { useCallback, useEffect, useState } from 'react';
import { Check, Copy, Smartphone } from 'lucide-react';
import type { BreezeState, PhoneSetup } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import type { Save } from '../views/SettingsView';
import { cardClass, inputClass, primaryButton, secondaryButton } from './Cards';

function Command({ children }: { children: string }) {
  const w = useWorkspace();
  const [copied, setCopied] = useState(false);
  return (
    <div className="flex items-center gap-2 rounded-xl border border-zinc-800 bg-[#0d0e11] pl-3">
      <code className="min-w-0 flex-1 overflow-x-auto py-2.5 font-mono text-xs whitespace-nowrap text-zinc-200">{children}</code>
      <button
        type="button"
        aria-label="Copy command"
        className="shrink-0 p-3 text-zinc-400 hover:text-amber-300"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(children);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          } catch {
            w.notify('Copying needs HTTPS or this computer. Select the text instead.');
          }
        }}
      >
        {copied ? <Check size={14} /> : <Copy size={14} />}
      </button>
    </div>
  );
}

function Step({ children, commands }: { children: React.ReactNode; commands: string[] }) {
  return (
    <div className="space-y-2 text-sm leading-relaxed text-zinc-300">
      <p>{children}</p>
      {commands.map((c) => (
        <Command key={c}>{c}</Command>
      ))}
      <p className="text-xs text-zinc-500">Run this on the computer that runs Breeze. This page updates by itself.</p>
    </div>
  );
}

export function PhoneSettings({ state, save }: { state: BreezeState; save: Save }) {
  const { client, notify } = useWorkspace();
  const [phone, setPhone] = useState<PhoneSetup>();
  const [code, setCode] = useState<{ code: string; expires: string; link: string; qr: string }>();
  const [address, setAddress] = useState(state.settings.notify.app_url);
  const load = useCallback(async () => {
    if (document.hidden) return;
    try {
      setPhone(await client.phone());
    } catch {
      // The connection banner already says so.
    }
  }, [client]);
  const done = !!code && !!phone?.signed_in;
  const waiting = phone?.setup !== 'ready' || (!!code && !done);
  useEffect(() => {
    void load();
    if (!waiting) return;
    const timer = setInterval(load, 3000);
    return () => clearInterval(timer);
  }, [load, waiting, state.settings.notify.app_url]);
  const show = async () => {
    try {
      const next = await client.phoneCode();
      setPhone((p) => p && { ...p, signed_in: false });
      setCode(next);
    } catch (err) {
      notify(errorMessage(err, 'Could not make a code'));
    }
  };
  const link = 'text-amber-300 underline underline-offset-2';
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Smartphone className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Phone</h2>
      </div>
      {phone && phone.setup !== 'ready' && (
        <p className="text-sm leading-relaxed text-zinc-400">
          Your phone reaches this computer through Tailscale, a private network between your own devices. It’s free for personal use.
        </p>
      )}
      {phone?.setup === 'install' && (
        <Step commands={['curl -fsSL https://tailscale.com/install.sh | sh', 'sudo tailscale up']}>
          <b>1 of 3.</b> Install Tailscale and sign in. Then install the Tailscale app on your phone and use the same account.{' '}
          <a className={link} href="https://tailscale.com/download" target="_blank" rel="noreferrer">
            All downloads
          </a>
        </Step>
      )}
      {phone?.setup === 'signin' && (
        <Step commands={['sudo tailscale up']}>
          <b>2 of 3.</b> Connect Tailscale on this computer. Use the same account on your phone.
        </Step>
      )}
      {phone?.setup === 'serve' && (
        <Step commands={[`sudo tailscale serve --bg ${phone.port || '8787'}`]}>
          <b>3 of 3.</b> Give Breeze a private address. The first time, Tailscale may print a link for turning on HTTPS. Open it, then run
          the command again.
        </Step>
      )}
      {phone?.setup === 'ready' && !code && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="min-w-0 text-sm break-words text-zinc-400">
            Your phone can open <span className="text-zinc-200">{phone.address.replace('https://', '')}</span>
          </p>
          <button type="button" className={primaryButton} onClick={() => void show()}>
            Set up a phone
          </button>
        </div>
      )}
      {done && (
        <p role="status" className="flex items-center gap-2 text-sm text-emerald-300">
          <Check size={16} /> Your phone is signed in.
        </p>
      )}
      {code && !done && (
        <div className="flex flex-col items-center gap-5 sm:flex-row sm:items-start">
          <img
            alt="QR code for signing in on a phone"
            className="size-44 shrink-0 rounded-xl"
            src={'data:image/svg+xml,' + encodeURIComponent(code.qr)}
          />
          <div className="space-y-3 text-sm leading-relaxed text-zinc-300">
            <p>Scan this with your phone’s camera, with Tailscale turned on there.</p>
            <p>
              If Breeze asks for a code, enter
              <span className="mt-1 block font-mono text-xl tracking-widest text-zinc-50 select-all">{code.code}</span>
            </p>
            <p className="text-xs text-zinc-500">
              It works once, until {new Date(code.expires).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}.{' '}
              <button type="button" className={link} onClick={() => void show()}>
                New code
              </button>
            </p>
          </div>
        </div>
      )}
      <details className="text-xs text-zinc-400">
        <summary className="w-fit py-1">Use a different address</summary>
        <form
          className="mt-2 flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void save({ notify: { app_url: address } }, 'Address saved');
          }}
        >
          <label className="block min-w-52 flex-1">
            HTTPS address of your own proxy. Leave empty to use Tailscale.
            <input
              className={`${inputClass} mt-1 text-xs`}
              placeholder="https://breeze.example.com"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
            />
          </label>
          <button className={secondaryButton}>Save</button>
        </form>
      </details>
    </section>
  );
}
