import { useCallback, useEffect, useState } from 'react';
import { BellRing, X } from 'lucide-react';
import type { BreezeClient, BreezeState, PushDevice } from '../lib/api';
import { isInstalled, isIOS } from '../lib/device';
import { errorMessage } from '../lib/format';
import { type PushState, pushState, thisDevice, turnOffPush, turnOnPush } from '../lib/push';
import { useWorkspace } from '../lib/workspace';
import type { Save } from '../views/SettingsView';
import { cardClass, inputClass, primaryButton, secondaryButton } from './Cards';

const DISMISSED = 'breeze.push_later';

/** Offers notifications once, in the installed app. */
export function NotifyPrompt({ client }: { client: BreezeClient }) {
  const { notify } = useWorkspace();
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!isInstalled() || localStorage.getItem(DISMISSED)) return;
    void pushState().then((s) => setOpen(s === 'off' && Notification.permission === 'default'));
  }, []);
  if (!open) return null;
  const close = () => {
    localStorage.setItem(DISMISSED, '1');
    setOpen(false);
  };
  return (
    <div className="flex items-center gap-3 border-b border-line bg-primary/[.07] px-4 py-2.5 text-sm">
      <BellRing aria-hidden="true" size={17} className="shrink-0 text-accent" />
      <span className="min-w-0 flex-1 text-ink">Get told when Breeze needs you?</span>
      <button
        type="button"
        className={primaryButton}
        onClick={async () => {
          try {
            await turnOnPush(client);
            notify('Notifications are on');
          } catch (err) {
            notify(errorMessage(err, 'Could not turn on notifications'));
          }
          close();
        }}
      >
        Turn on
      </button>
      <button type="button" aria-label="Not now" className="-mr-2 p-2 text-dim hover:text-ink" onClick={close}>
        <X size={16} />
      </button>
    </div>
  );
}

export function NotificationSettings({ state, save }: { state: BreezeState; save: Save }) {
  const { client, notify } = useWorkspace();
  const n = state.settings.notify;
  const [here, setHere] = useState<PushState>();
  const [devices, setDevices] = useState<PushDevice[]>([]);
  const [busy, setBusy] = useState(false);
  const [quietStart, setQuietStart] = useState(n.quiet_start);
  const [quietEnd, setQuietEnd] = useState(n.quiet_end);
  const load = useCallback(async () => {
    setHere(await pushState());
    setDevices((await client.phone()).devices);
  }, [client]);
  useEffect(() => {
    load().catch(() => {});
  }, [load]);
  const run = async (action: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await action();
      notify(done);
    } catch (err) {
      notify(errorMessage(err, 'Something went wrong'));
    }
    await load().catch(() => {});
    setBusy(false);
  };
  const on = here === 'on' && devices.some((d) => d.id === thisDevice());
  const others = devices.filter((d) => d.id !== thisDevice());
  const row = 'flex min-h-9 items-center justify-between gap-3 text-sm';
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <BellRing className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Notifications</h2>
      </div>
      <p className="text-xs leading-relaxed text-dim">
        Breeze tells you when it needs your OK, when something it’s watching has news and when a long answer is ready. Messages are
        encrypted on their way through Apple, Google or Mozilla.
      </p>
      <div className="space-y-1">
        <div className={row}>
          <span className="text-ink">
            This device
            {here === 'blocked' && (
              <span className="block text-xs text-faint">Blocked. Allow notifications for Breeze in your device settings.</span>
            )}
            {here === 'unsupported' && (
              <span className="block text-xs text-faint">
                {isIOS() && !isInstalled()
                  ? 'Add Breeze to your Home Screen, then open it from there.'
                  : 'This browser can’t receive them here.'}
              </span>
            )}
          </span>
          {(here === 'on' || here === 'off') && (
            <button
              type="button"
              className={on ? secondaryButton : primaryButton}
              disabled={busy}
              onClick={() =>
                void (on
                  ? run(() => turnOffPush(client), 'Notifications are off here')
                  : run(() => turnOnPush(client), 'Notifications are on'))
              }
            >
              {on ? 'Turn off' : 'Turn on'}
            </button>
          )}
        </div>
        {others.map((d) => (
          <div key={d.id} className={row}>
            <span className="min-w-0 truncate text-soft">{d.name}</span>
            <button
              type="button"
              className={secondaryButton}
              aria-label={`Turn off notifications on ${d.name}`}
              disabled={busy}
              onClick={() => void run(() => client.removePush(d.id), `Notifications are off on ${d.name}`)}
            >
              Turn off
            </button>
          </div>
        ))}
      </div>
      {!state.device && (
        <>
          <form
            className="flex flex-wrap items-end gap-x-3 gap-y-4 border-t border-line pt-4 text-xs text-dim"
            onSubmit={(e) => {
              e.preventDefault();
              void save({ notify: { quiet_start: quietStart, quiet_end: quietEnd } }, 'Quiet hours saved');
            }}
          >
            <label className="block min-w-0 flex-1 sm:flex-none">
              Quiet from
              <input type="time" className={`${inputClass} mt-1`} value={quietStart} onChange={(e) => setQuietStart(e.target.value)} />
            </label>
            <label className="block min-w-0 flex-1 sm:flex-none">
              until
              <input type="time" className={`${inputClass} mt-1`} value={quietEnd} onChange={(e) => setQuietEnd(e.target.value)} />
            </label>
            {(quietStart !== n.quiet_start || quietEnd !== n.quiet_end) && <button className={`${primaryButton} mb-0.5`}>Save</button>}
            <p className="w-full text-faint">Only things that need you get through during quiet hours.</p>
          </form>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <label className="flex items-center gap-2 text-xs text-soft">
              <input
                type="checkbox"
                checked={n.include_details}
                onChange={(e) => void save({ notify: { include_details: e.target.checked } }, 'Notifications saved')}
              />
              Show chat titles and message details
            </label>
            {devices.length > 0 && (
              <button
                type="button"
                className={secondaryButton}
                disabled={busy}
                onClick={() => void run(() => client.testNotify(), 'Test sent')}
              >
                Send a test
              </button>
            )}
          </div>
        </>
      )}
    </section>
  );
}
