import { useEffect, useRef, useState } from 'react';
import { useWorkspace } from '../lib/workspace';
import { manageUsage, openSignIn } from '../lib/signin';
import { errorMessage } from '../lib/format';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { Select } from './Fields';
import type { BreezeClient, ChatGPTState } from '../lib/api';

export function ManageUsage() {
  return (
    <a
      href={manageUsage}
      target="_blank"
      rel="noreferrer"
      className="link"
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
      className="m-auto max-w-sm rounded-2xl border border-edge bg-control p-6 text-ink backdrop:bg-scrim"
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
    <fieldset disabled={busy} className="min-w-0 space-y-3 text-xs leading-relaxed text-dim">
      {active ? (
        <>
          {selected && <Welcome />}
          <div className="flex flex-wrap items-center gap-3">
            <span className="break-all font-medium text-ink">{active.label}</span>
            <ManageUsage />
            <button type="button" className="ml-auto text-soft hover:underline" onClick={() => void run('signout')}>
              Sign out
            </button>
          </div>
          <div className="flex items-center gap-2">
            <Select
              aria-label="ChatGPT model"
              value={plan.model || ''}
              className="min-w-0"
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
            </Select>
            <button type="button" className={secondaryButton + ' shrink-0'} onClick={() => void run('refresh')}>
              Refresh models
            </button>
          </div>
          <label className="flex cursor-pointer items-start gap-2">
            <input
              className="mt-1"
              type="checkbox"
              checked={plan.background}
              onChange={(e) => void run('configure', { background: e.target.checked })}
            />
            <span>
              <strong className="block text-ink">Let Breeze use your plan while you’re away</strong>
              Chats that keep going on their own send their messages, shared memory and tool results to OpenAI, even when Breeze isn’t open.
              This uses your allowance.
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
            limits and any enabled credits apply. This includes chats you asked to keep going while you’re away. You can turn that off later.
          </p>
          <p>
            Breeze keeps your account label and encrypted credentials on this computer. Signing out removes the credentials. Breeze can’t
            read your ChatGPT conversations.
          </p>
          {!!plan.accounts?.length && (
            <Select
              aria-label="ChatGPT account"
              value={registration}
              onChange={(e) => setRegistration(e.target.value)}
            >
              {plan.accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.label}
                </option>
              ))}
              <option value="">Use a different account</option>
            </Select>
          )}
          <button
            type="button"
            className="rounded-full bg-strong px-5 py-2.5 text-sm font-medium text-page hover:opacity-90 disabled:opacity-60"
            onClick={() => void run('signin', { account: registration })}
          >
            {busy ? 'Connecting…' : 'Continue with ChatGPT'}
          </button>
        </>
      )}
      {(error || plan.problem) && (
        <p role="alert" className="text-accent">
          {error || plan.problem} {!active && <ManageUsage />}
        </p>
      )}
    </fieldset>
  );
}
