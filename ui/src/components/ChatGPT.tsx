import { useEffect, useRef, useState } from 'react';
import { useWorkspace } from '../lib/workspace';
import { manageUsage, openSignIn } from '../lib/signin';
import { errorMessage } from '../lib/format';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import type { BreezeClient, ChatGPTState } from '../lib/api';

export function ManageUsage() {
  const w = useWorkspace();
  return (
    <a
      href={manageUsage}
      target="_blank"
      rel="noreferrer"
      className="text-amber-300 hover:underline"
      onClick={(event) => {
        if (window.__BREEZE_CONNECTION__) {
          event.preventDefault();
          void Promise.resolve(openSignIn(manageUsage)).catch(() => w.notify('Open chatgpt.com/settings/usage in your browser.'));
        }
      }}
    >
      Manage usage ↗
    </a>
  );
}
function Welcome() {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!localStorage.getItem('breeze.chatgpt.welcome') && el?.showModal && !el.open) el.showModal();
  }, []);
  return (
    <dialog
      ref={ref}
      onClose={() => localStorage.setItem('breeze.chatgpt.welcome', '1')}
      className="m-auto max-w-sm rounded-2xl border border-zinc-700 bg-zinc-900 p-6 text-zinc-200 backdrop:bg-black/70"
    >
      <h3 className="mb-3 text-base font-semibold">You’re using your ChatGPT plan</h3>
      <p>
        Eligible Breeze requests use your plan allowance and any credits you’ve enabled. Review or limit Breeze usage in ChatGPT settings.
      </p>
      <div className="mt-4 flex items-center justify-between">
        <ManageUsage />
        <button type="button" className={primaryButton} onClick={() => ref.current?.close()}>
          Got it
        </button>
      </div>
    </dialog>
  );
}

export function ChatGPTSettings({ plan, selected }: { plan: ChatGPTState; selected: boolean }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [link, setLink] = useState('');
  const [error, setError] = useState('');
  const [registration, setRegistration] = useState(plan.accounts?.[0]?.id ?? '');
  const active = plan.accounts?.find((a) => a.id === plan.active);
  const run = async (action: Parameters<BreezeClient['chatGPT']>[0], fields?: Parameters<BreezeClient['chatGPT']>[2]) => {
    setBusy(true);
    setError('');
    try {
      const response = await w.client.chatGPT(action, plan.revision, fields);
      setLink(response.authorize || '');
      if (response.authorize && window.__BREEZE_CONNECTION__) await openSignIn(response.authorize);
      if (action === 'signout') {
        setRegistration(plan.active || '');
        w.notify('Signed out of ChatGPT');
      }
    } catch (e) {
      setError(errorMessage(e, 'Could not update ChatGPT access'));
    } finally {
      w.refresh();
      setBusy(false);
    }
  };
  useEffect(() => {
    if (!plan.pending) return;
    const timer = window.setInterval(w.refresh, 3000);
    return () => window.clearInterval(timer);
  }, [plan.pending, w.refresh]);
  return (
    <fieldset disabled={busy} className="min-w-0 space-y-3 text-xs leading-relaxed text-zinc-400">
      {active ? (
        <>
          {selected && <Welcome />}
          <div className="flex flex-wrap items-center gap-3">
            <span className="break-all font-medium text-zinc-100">{active.label}</span>
            <ManageUsage />
            <button type="button" className="ml-auto text-zinc-300 hover:underline" onClick={() => void run('signout')}>
              Sign out
            </button>
          </div>
          <div className="flex items-center gap-2">
            <select
              aria-label="ChatGPT model"
              value={plan.model || ''}
              className={inputClass + ' min-w-0'}
              onChange={(e) => void run('configure', { model: e.target.value })}
            >
              {!plan.model && (
                <option value="" disabled>
                  Choose a ChatGPT model
                </option>
              )}
              {plan.models?.map((m) => (
                <option key={m.slug} value={m.slug}>
                  {m.display_name}
                </option>
              ))}
            </select>
            <button type="button" className={secondaryButton + ' shrink-0'} onClick={() => void run('refresh')}>
              Refresh models
            </button>
          </div>
          <label className="flex cursor-pointer items-start gap-2">
            <input
              className="mt-1 accent-amber-400"
              type="checkbox"
              checked={plan.background}
              onChange={(e) => void run('configure', { background: e.target.checked })}
            />
            <span>
              <strong className="block text-zinc-100">Allow my ChatGPT plan for goals</strong>
              Existing and future goals that use ChatGPT may send their instructions, shared context and tool results to OpenAI, even when
              Breeze’s window is closed. This uses your allowance. Local-only goals stay local.
            </span>
          </label>
        </>
      ) : plan.pending ? (
        <>
          <p>Finish sign-in in your browser on this computer. Return here to select your model.</p>
          <div className="flex flex-wrap items-center gap-3">
            {link && (
              <button
                type="button"
                className={primaryButton}
                onClick={() => void Promise.resolve(openSignIn(link)).catch(() => setError('Could not open your browser.'))}
              >
                Open ChatGPT ↗
              </button>
            )}
            <button type="button" className={secondaryButton} onClick={() => void run('cancel')}>
              Cancel sign-in
            </button>
          </div>
        </>
      ) : (
        <>
          <p>
            Use your eligible ChatGPT plan in Breeze. Chat history, shared memory and tool results go to OpenAI with your requests. Plan
            limits and any enabled credits apply. Goals need separate permission.
          </p>
          <p>
            Breeze keeps your account label and encrypted credentials on this computer. Signing out removes the credentials. Breeze can’t
            read your ChatGPT conversations.
          </p>
          {!!plan.accounts?.length && (
            <select
              aria-label="ChatGPT account"
              className={inputClass}
              value={registration}
              onChange={(e) => setRegistration(e.target.value)}
            >
              {plan.accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.label}
                </option>
              ))}
              <option value="">Use a different account</option>
            </select>
          )}
          <button
            type="button"
            className="rounded-full bg-white px-5 py-2.5 text-sm font-medium text-zinc-950 hover:bg-zinc-200 disabled:opacity-60"
            onClick={() => void run('signin', { account: registration })}
          >
            {busy ? 'Connecting…' : 'Continue with ChatGPT'}
          </button>
        </>
      )}
      {(error || plan.problem) && (
        <p role="alert" className="text-amber-200">
          {error || plan.problem} {!active && <ManageUsage />}
        </p>
      )}
    </fieldset>
  );
}
