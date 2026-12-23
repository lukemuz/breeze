import { useCallback, useEffect, useRef, useState } from 'react';
import { Share, SquarePlus, Wind } from 'lucide-react';
import { BreezeClient } from '../lib/api';
import type { Connection } from '../lib/connection';
import { errorMessage } from '../lib/format';
import { inputClass, primaryButton } from './Cards';

function Page({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <main className="flex h-full w-full flex-col items-center overflow-y-auto bg-[#0d0e11] px-6 pt-safe pb-safe text-zinc-100">
      <div className="my-auto w-full max-w-sm space-y-6 py-8">
        <Wind aria-hidden="true" className="size-9 text-amber-400" />
        <h1 className="text-2xl font-semibold">{title}</h1>
        {children}
      </div>
    </main>
  );
}

const pretty = (code: string) => code.replace(/-/g, '').replace(/^(.{4})(.+)$/, '$1-$2');

/** iOS gives the Home Screen app its own storage, so signing in here would not carry over. */
export function AddToHomeScreen({ code, onSkip }: { code: string; onSkip: () => void }) {
  useEffect(() => {
    // Without a start address, iOS opens the app at this page, code included.
    document.querySelector('link[rel=manifest]')?.setAttribute('href', '/phone.webmanifest');
  }, []);
  const step = 'flex items-start gap-3';
  const icon = 'mt-0.5 size-5 shrink-0 text-amber-300';
  return (
    <Page title="Add Breeze to your Home Screen">
      <ol className="space-y-4 text-[15px] leading-relaxed text-zinc-300">
        <li className={step}>
          <Share aria-hidden="true" className={icon} />
          <span>
            Tap <b className="text-zinc-100">Share</b>. It may be behind the <b className="text-zinc-100">•••</b> button.
          </span>
        </li>
        <li className={step}>
          <SquarePlus aria-hidden="true" className={icon} />
          <span>
            Choose <b className="text-zinc-100">Add to Home Screen</b>. Keep <b className="text-zinc-100">Open as Web App</b> on if you see
            it.
          </span>
        </li>
        <li className={step}>
          <Wind aria-hidden="true" className={icon} />
          <span>Open Breeze from your Home Screen. If it asks for a code, enter this one.</span>
        </li>
      </ol>
      <p className="rounded-2xl border border-white/10 bg-white/[.04] py-4 text-center font-mono text-2xl tracking-widest select-all">
        {pretty(code)}
      </p>
      <button type="button" className="text-sm text-zinc-400 underline underline-offset-4" onClick={onSkip}>
        Use it in the browser instead
      </button>
    </Page>
  );
}

export function SignIn({ connection, code, onToken }: { connection: Connection; code: string; onToken: (token: string) => void }) {
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const redeem = useCallback(
    async (value: string) => {
      value = value.trim();
      if (!value) return;
      setBusy(true);
      setProblem('');
      try {
        // A token is much longer than a code.
        if (value.length > 20) {
          await new BreezeClient(connection.url, value).getState();
          return onToken(value);
        }
        onToken((await new BreezeClient(connection.url, '').pair(value)).token);
      } catch (err) {
        const status = (err as { status?: number }).status;
        setProblem(
          status === 401
            ? 'That token is wrong.'
            : status
              ? errorMessage(err, '')
              : `Can’t reach Breeze at ${connection.url}. Is Tailscale on?`,
        );
      } finally {
        setBusy(false);
      }
    },
    [connection.url, onToken],
  );
  // A code works once, so never send the one in the address twice.
  const tried = useRef('');
  useEffect(() => {
    if (!code || tried.current === code) return;
    tried.current = code;
    void redeem(code);
  }, [code, redeem]);
  return (
    <Page title="Sign in to Breeze">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          void redeem(text);
        }}
      >
        <label className="block text-sm text-zinc-400">
          Code
          <input
            autoCapitalize="characters"
            autoComplete="off"
            autoCorrect="off"
            spellCheck={false}
            placeholder="ABCD-2345"
            className={`${inputClass} mt-1.5 font-mono text-lg tracking-wider`}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
        </label>
        {problem && (
          <p role="alert" className="text-sm text-rose-300">
            {problem}
          </p>
        )}
        <button className={`${primaryButton} w-full justify-center py-2.5 text-sm`} disabled={busy || !text.trim()}>
          {busy ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
      <p className="text-sm leading-relaxed text-zinc-400">
        Get a code where you already use Breeze, under <b className="text-zinc-300">Settings → Phone</b>. On the computer that runs Breeze,
        you can enter the token from <code className="font-mono text-zinc-300">~/.breeze/token</code> instead.
      </p>
    </Page>
  );
}
