import { FolderGit2 } from 'lucide-react';
import { permissionLabel } from '../lib/chat';
import { errorMessage } from '../lib/format';
import { isAgent } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Changes } from './Changes';
import { Menu } from './Menu';

/** Whether this chat asks before it changes files or runs commands in its folder. */
export function Access({ folder, provider, disabled }: { folder: string; provider?: string; disabled: boolean }) {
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
  return (
    <div className="flex min-w-0 flex-1 items-center gap-2 pl-2 text-xs text-dim">
      <FolderGit2 size={14} className="shrink-0 text-faint" />
      <span className="truncate">{w.folderTitle(folder)}</span>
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
        onChange={(e) => void attempt(w.client.setAuto(session, e.target.value === 'auto'))}
      >
        {/* Antigravity edits files in its project without asking. */}
        <option value="ask">{provider === 'agy' ? 'Ask before commands' : 'Ask me first'}</option>
        {/* A phone can take this permission away, but not give it. */}
        <option value="auto" disabled={!!w.state?.device && !auto}>
          Approve for me
        </option>
      </select>
      {session && <Changes key={session} folder={folder} session={session} />}
    </div>
  );
}
