import { useState } from 'react';
import { readSelection } from '../lib/connections';
import { useWorkspace } from '../lib/workspace';
import type { BreezeState, MCPServer } from '../lib/api';
import { errorMessage } from '../lib/format';
import { cardClass, secondaryButton } from './Cards';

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
  const servers = state?.mcp?.filter((s) => s.tools.length) || [];
  if (!servers.length && !value.length) return null;
  const missing = value.filter((id) => !servers.some((s) => s.tools.some((t) => t.id === id)));
  return (
    <details className="my-1 text-xs text-zinc-400">
      <summary className="w-fit cursor-pointer py-1 hover:text-amber-200">
        {value.length ? (
          <span className="text-amber-300">
            {value.length} tool{value.length === 1 ? '' : 's'} ·{' '}
            {servers
              .filter((s) => s.tools.some((t) => value.includes(t.id)))
              .map((s) => (s.remote ? s.description : s.id))
              .join(', ')}
          </span>
        ) : (
          'External tools'
        )}
        {missing.length > 0 && ' · review access'}
      </summary>
      <fieldset disabled={disabled} className="max-h-[32vh] space-y-2 overflow-auto py-2">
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
          <button type="button" className="block text-amber-300" onClick={() => change([])}>
            Clear selection
          </button>
        )}
        {servers.map((s) => {
          const access = readSelection(s, value);
          const toggleTool = (t: MCPServer['tools'][number]) => (
            <label className="flex cursor-pointer items-start gap-2 py-1.5" key={t.id}>
              <input
                type="checkbox"
                className="mt-0.5 accent-amber-400"
                checked={value.includes(t.id)}
                disabled={value.length >= 32 && !value.includes(t.id)}
                onChange={(e) => change(e.currentTarget.checked ? [...value, t.id] : value.filter((id) => id !== t.id))}
              />
              <span className="min-w-0 break-words">
                <span className="text-zinc-200">{s.remote ? t.name.replaceAll('_', ' ') : t.name}</span> ·{' '}
                {t.read_only ? 'read' : allowed.includes(t.id) ? 'always allowed here' : 'ask first'}
                {!t.read_only && allowed.includes(t.id) && (
                  <button
                    type="button"
                    className="ml-2 text-amber-300"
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
                <p className="font-medium text-zinc-200">{s.id}</p>
                {s.tools.map(toggleTool)}
              </div>
            );
          return (
            <div key={s.id} className="border-t border-white/5 pt-1.5">
              <label className="flex cursor-pointer items-center gap-2 py-1">
                <input
                  type="checkbox"
                  className="accent-amber-400"
                  ref={(input) => {
                    if (input) input.indeterminate = access.count > 0 && !access.selected;
                  }}
                  checked={access.selected}
                  disabled={!access.total || (!access.selected && access.withReads.length > 32)}
                  onChange={(e) => change(e.currentTarget.checked ? access.withReads : access.without)}
                />
                <span className="break-words">
                  <strong className="font-medium text-zinc-100">{s.description}</strong> · read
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
    </details>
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
      <summary className="cursor-pointer text-sm font-medium text-zinc-200">Custom MCP servers</summary>
      <div className="mt-3 space-y-3 text-xs leading-relaxed text-zinc-400">
        <p>
          Discovery runs the configured program with your account permissions. Only use servers you trust. Select tools separately in Chat.
        </p>
        {state.mcp
          ?.filter((s) => !s.remote)
          .map((s) => (
            <div className="space-y-2 border-t border-white/10 pt-3" key={s.id}>
              <p>
                <strong className="text-zinc-100">{s.id}</strong> · {s.description}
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
          <p role="alert" className="text-rose-300">
            {state.connector_error}
          </p>
        )}
        {problem && (
          <p role="alert" className="text-rose-300">
            {problem}
          </p>
        )}
        <details>
          <summary className="cursor-pointer text-zinc-300">Add a local server</summary>
          <p className="my-2">
            Edit <code>~/.breeze/connectors.json</code> on the machine running Breeze. Use the real path to a stdio MCP server. Only list
            verified reads under <code>read_only</code>. These can run unattended.
          </p>
          <pre className="overflow-auto rounded-lg bg-black/30 p-3">{example}</pre>
          <button type="button" className={secondaryButton + ' mt-2'} onClick={() => w.refresh()}>
            Reload configuration
          </button>
        </details>
      </div>
    </details>
  );
}
