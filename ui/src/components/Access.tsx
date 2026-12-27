import { Check, ChevronDown } from 'lucide-react';
import { permissionLabel } from '../lib/chat';
import { errorMessage } from '../lib/format';
import { isAgent } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Changes } from './Changes';
import { Menu } from './Menu';

/** Whether this chat asks before it changes files or runs commands in the folder it works in. */
export function Access({ folder, provider, disabled, bare, onOpenChanges }: {
  folder: string;
  /** Words instead of a form field, for the calm screens. */
  bare?: boolean;
  provider?: string;
  disabled: boolean;
  onOpenChanges?: () => void;
}) {
  const w = useWorkspace();
  const session = w.state?.session_id ?? '';
  const auto = !!w.state?.chat_auto;
  const allowed = (w.state?.chat_allowed ?? []).flatMap((id) => {
    const label = permissionLabel(id);
    return label ? [{ id, label }] : [];
  });
  const attempt = async (change: Promise<unknown>) => {
    try {
      await change;
    } catch (err) {
      w.notify(errorMessage(err, 'Could not change this'));
    }
    w.refresh();
  };
  const setAuto = (on: boolean) => void attempt(w.client.setAuto(session, on));
  if (bare)
    return (
      <>
        <Menu
          label="Permission to change files and run commands"
          title={
            isAgent(provider)
              ? 'The agent decides which steps are safe and still asks about the others.'
              : 'Commands run in a sandbox limited to this folder. Anything outside it always asks.'
          }
          className={
            'inline-flex h-7 shrink-0 items-center gap-1 rounded-lg border px-2 text-xs font-medium transition hover:border-edge ' +
            (auto
              ? 'border-primary/35 bg-primary/10 text-accent'
              : 'border-line bg-surface text-dim hover:text-ink')
          }
          disabled={disabled}
          items={[
            { label: provider === 'agy' ? 'Ask before commands' : 'Ask me first', icon: auto ? undefined : Check, onSelect: () => setAuto(false) },
            // A phone can take this permission away, but not give it.
            { label: 'Approve for me', icon: auto ? Check : undefined, disabled: !!w.state?.device && !auto, onSelect: () => setAuto(true) },
            ...(auto ? [] : allowed.map((a) => ({ label: 'Ask again: ' + a.label, onSelect: () => void attempt(w.client.askAgain(session, a.id)) }))),
          ]}
        >
          <span>{auto ? 'Approve for me' : provider === 'agy' ? 'Ask before commands' : 'Ask first'}</span>
          {!auto && allowed.length > 0 && <span className="text-[11px] text-faint">· {allowed.length}</span>}
          <ChevronDown size={12} className="shrink-0 opacity-70" />
        </Menu>
        {session && <Changes key={session + ':' + folder} folder={folder} session={session} onOpen={onOpenChanges} />}
      </>
    );
  return (
    <div className="flex min-w-0 items-center gap-2 text-xs text-dim">
      {allowed.length > 0 && !auto && (
        <Menu
          label="Always allowed in this chat"
          className="shrink-0 rounded-lg px-2 py-1 hover:bg-hover hover:text-ink"
          items={allowed.map((a) => ({ label: 'Ask again: ' + a.label, onSelect: () => void attempt(w.client.askAgain(session, a.id)) }))}
        >
          {allowed.length} always allowed
        </Menu>
      )}
      <select
        aria-label="Permission to change files and run commands"
        title={
          isAgent(provider)
            ? 'The agent decides which steps are safe and still asks about the others.'
            : 'Commands run in a sandbox limited to this folder. Anything outside it always asks.'
        }
        className={'shrink-0 cursor-pointer rounded-lg bg-page px-2 py-1 hover:text-ink ' + (auto ? 'text-accent' : '')}
        disabled={disabled}
        value={auto ? 'auto' : 'ask'}
        onChange={(e) => setAuto(e.target.value === 'auto')}
      >
        {/* Antigravity edits files in its project without asking. */}
        <option value="ask">{provider === 'agy' ? 'Ask before commands' : 'Ask me first'}</option>
        {/* A phone can take this permission away, but not give it. */}
        <option value="auto" disabled={!!w.state?.device && !auto}>
          Approve for me
        </option>
      </select>
      {session && <Changes key={session + ':' + folder} folder={folder} session={session} onOpen={onOpenChanges} />}
    </div>
  );
}
