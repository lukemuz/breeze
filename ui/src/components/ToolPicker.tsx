import { useState } from 'react';
import { Plug } from 'lucide-react';
import { readSelection } from '../lib/connections';
import { useWorkspace } from '../lib/workspace';
import type { BreezeState, MCPServer } from '../lib/api';
import { errorMessage } from '../lib/format';
import { cardClass, secondaryButton } from './Cards';
import { Sheet } from './Sheet';

export function ToolPicker({
  value,
  change,
  disabled,
}: {
  value: string[];
  change: (ids: string[]) => void;
  disabled?: boolean;
}) {
  const { state, client, notify, refresh } = useWorkspace();
  const allowed = state?.chat_allowed ?? [];
  const askAgain = async (id: string) => {
    try {
      await client.askAgain(state?.session_id ?? '', id);
    } catch (err) {
      notify(errorMessage(err, 'Could not change this'));
    }
    refresh();
  };
  const [open, setOpen] = useState(false);
  const servers = state?.mcp?.filter((s) => s.tools.length) || [];
  if (!servers.length && !value.length) return null;
  const missing = value.filter((id) => !servers.some((s) => s.tools.some((t) => t.id === id)));
  return (
    <>
      <button
        type="button"
        className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl px-2 text-xs text-dim hover:bg-hover hover:text-ink"
        aria-label={'External tools' + (value.length ? `. ${value.length} on` : '')}
        title="External tools"
        onClick={() => setOpen(true)}
      >
        <Plug size={16} className={missing.length ? 'text-accent' : ''} />
        {value.length > 0 && <span className="tabular-nums">{value.length}</span>}
      </button>
      <Sheet open={open} title="External tools" onClose={() => setOpen(false)}>
        <fieldset disabled={disabled} className="min-h-0 min-w-0 space-y-2 overflow-y-auto text-xs text-dim">
          <p>
            Selected reads can run in this conversation, also when it keeps going on its own. Breeze asks before it uses the others, unless you
            always allow one here. The model receives the results. Leaving Chat restores your default connections.
          </p>
        {missing.length > 0 && (
          <button type="button" className={secondaryButton} onClick={() => change(value.filter((id) => !missing.includes(id)))}>
            Remove unavailable tools ({missing.length})
          </button>
        )}
        {value.length > 0 && (
          <button type="button" className="block link" onClick={() => change([])}>
            Clear selection
          </button>
        )}
        {servers.map((s) => {
          const access = readSelection(s, value);
          const toggleTool = (t: MCPServer['tools'][number]) => (
            <label className="flex cursor-pointer items-start gap-2 py-1.5" key={t.id}>
              <input
                type="checkbox"
                className="mt-0.5 "
                checked={value.includes(t.id)}
                disabled={value.length >= 32 && !value.includes(t.id)}
                onChange={(e) => change(e.currentTarget.checked ? [...value, t.id] : value.filter((id) => id !== t.id))}
              />
              <span className="min-w-0 break-words">
                <span className="text-ink">{s.remote ? t.name.replaceAll('_', ' ') : t.name}</span> ·{' '}
                {t.read_only ? 'read' : allowed.includes(t.id) ? 'always allowed here' : 'ask first'}
                {!t.read_only && allowed.includes(t.id) && (
                  <button
                    type="button"
                    className="ml-2 link"
                    onClick={(e) => {
                      e.preventDefault();
                      void askAgain(t.id);
                    }}
                  >
                    Ask again
                  </button>
                )}
                {!s.remote && t.description && <span className="mt-0.5 block">{t.description}</span>}
              </span>
            </label>
          );
          if (!s.remote)
            return (
              <div key={s.id}>
                <p className="font-medium text-ink">{s.id}</p>
                {s.tools.map(toggleTool)}
              </div>
            );
          return (
            <div key={s.id} className="border-t border-line pt-1.5">
              <label className="flex cursor-pointer items-center gap-2 py-1">
                <input
                  type="checkbox"
                  className=""
                  ref={(input) => {
                    if (input) input.indeterminate = access.count > 0 && !access.selected;
                  }}
                  checked={access.selected}
                  disabled={!access.total || (!access.selected && access.withReads.length > 32)}
                  onChange={(e) => change(e.currentTarget.checked ? access.withReads : access.without)}
                />
                <span className="break-words">
                  <strong className="font-medium text-ink">{s.description}</strong> · read
                  {s.tools[0]?.account ? ' · ' + s.tools[0].account : ''}
                </span>
              </label>
              {access.total > 1 && (
                <details className="ml-5">
                  <summary className="cursor-pointer py-1">
                    Choose individual reads ({access.count} of {access.total})
                  </summary>
                  {s.tools.filter((t) => t.read_only).map(toggleTool)}
                </details>
              )}
              {s.tools.filter((t) => !t.read_only).map(toggleTool)}
            </div>
          );
        })}
        </fieldset>
      </Sheet>
    </>
  );
}

const example = JSON.stringify(
  [{ id: 'search', description: 'My search server', command: '/absolute/path/to/server', args: [], read_only: ['lookup'] }],
  null,
  2,
);
export function LocalTools({ state }: { state: BreezeState }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState('');
  const [problem, setProblem] = useState('');
  async function configure(s: MCPServer, action: 'discover' | 'disconnect') {
    setProblem('');
    setBusy(s.id);
    try {
      await w.client.configureTools(s, action);
    } catch (e) {
      setProblem(errorMessage(e, 'Cannot update tools'));
    } finally {
      w.refresh();
      setBusy('');
    }
  }
  return (
    <details
      className={cardClass}
      onToggle={(e) => {
        if (e.currentTarget.open) w.refresh();
      }}
    >
      <summary className="cursor-pointer text-sm font-medium text-ink">Custom MCP servers</summary>
      <div className="mt-3 space-y-3 text-xs leading-relaxed text-dim">
        <p>
          Discovery runs the configured program with your account permissions. Only use servers you trust. Select tools separately in Chat.
        </p>
        {state.mcp
          ?.filter((s) => !s.remote)
          .map((s) => (
            <div className="space-y-2 border-t border-line pt-3" key={s.id}>
              <p>
                <strong className="text-ink">{s.id}</strong> · {s.description}
              </p>
              {s.tools.length > 0 && (
                <>
                  <ul>
                    {s.tools.map((t) => (
                      <li key={t.id}>
                        {t.name} · {t.read_only ? 'read' : 'ask first'}
                      </li>
                    ))}
                  </ul>
                  <p>Disconnecting revokes access for all chats. To resume, select the tools again.</p>
                </>
              )}
              <div className="flex gap-2">
                <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void configure(s, 'discover')}>
                  {busy === s.id ? 'Working…' : s.tools.length ? 'Refresh tools' : 'Discover tools'}
                </button>
                {s.tools.length > 0 && (
                  <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void configure(s, 'disconnect')}>
                    Disconnect
                  </button>
                )}
              </div>
            </div>
          ))}
        {state.connector_error && (
          <p role="alert" className="text-danger">
            {state.connector_error}
          </p>
        )}
        {problem && (
          <p role="alert" className="text-danger">
            {problem}
          </p>
        )}
        <details>
          <summary className="cursor-pointer text-soft">Add a local server</summary>
          <p className="my-2">
            Edit <code>~/.breeze/connectors.json</code> on the machine running Breeze. Use the real path to a stdio MCP server. Only list
            verified reads under <code>read_only</code>. These can run unattended.
          </p>
          <pre className="overflow-auto rounded-lg bg-well p-3">{example}</pre>
          <button type="button" className={secondaryButton + ' mt-2'} onClick={() => w.refresh()}>
            Reload configuration
          </button>
        </details>
      </div>
    </details>
  );
}
