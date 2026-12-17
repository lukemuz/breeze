import { useEffect, useState } from 'react';
import { BellRing, BookOpen, Cpu, FolderTree, Globe, Sparkles } from 'lucide-react';
import type { BreezeState } from '../lib/api';
import type { Connection } from '../lib/connection';
import { cardClass, inputClass, primaryButton, secondaryButton } from '../components/Cards';

type Save = (payload: Record<string, unknown>, message?: string) => Promise<boolean>;

const MEMORY_KEYS = ['profile', 'loops', 'today'];

function MemoryEditor({ state, onSave }: { state: BreezeState; onSave: (key: string, content: string) => Promise<boolean> }) {
  const [key, setKey] = useState('profile');
  const [draft, setDraft] = useState('');
  const [dirty, setDirty] = useState(false);
  useEffect(() => {
    if (!dirty) setDraft(state.memory.find((d) => d.key === key)?.content ?? '');
  }, [key, dirty, state.memory]);
  return (
    <section className={`${cardClass} p-5`}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <BookOpen className="h-4 w-4 text-amber-400" />
          <div>
            <h2 className="text-base font-semibold text-zinc-100">Memory</h2>
            <p className="text-xs text-zinc-500">Plain Markdown on this machine. Breeze reads it every turn; you can edit it any time.</p>
          </div>
        </div>
        <div className="flex gap-1.5">
          {MEMORY_KEYS.map((k) => (
            <button
              key={k}
              type="button"
              onClick={() => {
                if (dirty && !window.confirm('Discard unsaved changes?')) return;
                setKey(k);
                setDirty(false);
              }}
              className={`rounded-lg px-2.5 py-1 font-mono text-xs transition ${
                key === k ? 'bg-amber-500/20 text-amber-300 ring-1 ring-amber-500/40' : 'bg-zinc-900 text-zinc-400 hover:text-zinc-200'
              }`}
            >
              {k}.md
            </button>
          ))}
        </div>
      </div>
      <textarea
        rows={9}
        value={draft}
        onChange={(e) => {
          setDraft(e.target.value);
          setDirty(true);
        }}
        className={`${inputClass} mt-3 font-mono text-xs leading-relaxed`}
      />
      <div className="mt-3 flex items-center justify-between">
        <span className="text-xs text-zinc-500">{dirty ? 'Unsaved changes' : 'Saved'}</span>
        <button
          type="button"
          disabled={!dirty}
          onClick={async () => {
            if (await onSave(key, draft)) setDirty(false);
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </section>
  );
}

function ModelSettings({ state, save }: { state: BreezeState; save: Save }) {
  const s = state.settings;
  const [orModel, setOrModel] = useState(s.openrouter_model);
  const [orKey, setOrKey] = useState('');
  const [localUrl, setLocalUrl] = useState(s.local_base_url);
  const [localModel, setLocalModel] = useState(s.local_model);
  const [name, setName] = useState(s.companion_name);
  const providers = [
    { id: 'openrouter', label: 'OpenRouter', sub: 'Any hosted model' },
    { id: 'local', label: 'Local', sub: 'Ollama, llama.cpp, LM Studio' },
    { id: 'mock', label: 'Demo', sub: 'No key, scripted replies' },
  ];
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Cpu className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Model</h2>
      </div>
      <div className="grid grid-cols-3 gap-2">
        {providers.map((p) => {
          const active = s.provider === p.id;
          return (
            <button
              key={p.id}
              type="button"
              onClick={() => save({ provider: p.id }, `Switched to ${p.label}`)}
              className={`rounded-xl border p-3 text-left transition ${active ? 'border-amber-500/60 bg-amber-500/10' : 'border-zinc-800 bg-[#0d0e11] hover:border-zinc-700'}`}
            >
              <div className={`text-sm font-medium ${active ? 'text-amber-200' : 'text-zinc-200'}`}>{p.label}</div>
              <div className="text-[11px] text-zinc-500">{p.sub}</div>
            </button>
          );
        })}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-zinc-400">
          OpenRouter model
          <input value={orModel} onChange={(e) => setOrModel(e.target.value)} placeholder="google/gemini-2.5-flash" className={`${inputClass} mt-1 text-xs`} />
        </label>
        <label className="block text-xs text-zinc-400">
          OpenRouter API key {s.has_openrouter_api_key ? '(saved)' : '(not set)'}
          <input type="password" value={orKey} onChange={(e) => setOrKey(e.target.value)} placeholder={s.has_openrouter_api_key ? '••••••••' : 'sk-or-v1-…'} className={`${inputClass} mt-1 text-xs`} />
        </label>
        <label className="block text-xs text-zinc-400">
          Local server URL
          <input value={localUrl} onChange={(e) => setLocalUrl(e.target.value)} placeholder="http://127.0.0.1:11434" className={`${inputClass} mt-1 font-mono text-xs`} />
        </label>
        <label className="block text-xs text-zinc-400">
          Local model
          <input value={localModel} onChange={(e) => setLocalModel(e.target.value)} placeholder="qwen3:30b" className={`${inputClass} mt-1 font-mono text-xs`} />
        </label>
        <label className="block text-xs text-zinc-400">
          Assistant name
          <input value={name} onChange={(e) => setName(e.target.value)} className={`${inputClass} mt-1 text-xs`} />
        </label>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {s.has_openrouter_api_key && (
          <button
            type="button"
            onClick={() => window.confirm('Remove the saved OpenRouter key?') && save({ clear_openrouter_api_key: true }, 'Key removed')}
            className={secondaryButton}
          >
            Remove key
          </button>
        )}
        <button
          type="button"
          onClick={async () => {
            const payload: Record<string, unknown> = { openrouter_model: orModel, local_base_url: localUrl, local_model: localModel, companion_name: name };
            if (orKey.trim()) payload.openrouter_api_key = orKey.trim();
            if (await save(payload)) setOrKey('');
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </section>
  );
}

function NotifySettings({ state, save, onTest }: { state: BreezeState; save: Save; onTest: () => void }) {
  const n = state.settings.notify;
  const [url, setUrl] = useState(n.ntfy_url);
  const [token, setToken] = useState('');
  const [quietStart, setQuietStart] = useState(n.quiet_start);
  const [quietEnd, setQuietEnd] = useState(n.quiet_end);
  const [details, setDetails] = useState(n.include_details);
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <BellRing className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Phone notifications</h2>
      </div>
      <p className="text-xs text-zinc-400">
        Breeze pushes to your phone through <a className="text-amber-400 hover:underline" href="https://ntfy.sh" target="_blank" rel="noreferrer">ntfy</a> when a goal
        finds something, needs an answer, or stops. Install the ntfy app, subscribe to a hard-to-guess topic, and paste its URL here.
        Anyone who knows a public topic name can read it, so use a long random name or your own ntfy server with a token.
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-zinc-400">
          Topic URL
          <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://ntfy.sh/breeze-7f3a9c…" className={`${inputClass} mt-1 font-mono text-xs`} />
        </label>
        <label className="block text-xs text-zinc-400">
          Access token {n.has_ntfy_token ? '(saved)' : '(optional)'}
          <input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder={n.has_ntfy_token ? '••••••••' : 'tk_…'} className={`${inputClass} mt-1 font-mono text-xs`} />
        </label>
        <div className="flex items-end gap-2 text-xs text-zinc-400">
          <label className="block">
            Quiet from
            <input value={quietStart} onChange={(e) => setQuietStart(e.target.value)} placeholder="22:00" className={`${inputClass} mt-1 w-24 font-mono text-xs`} />
          </label>
          <label className="block">
            until
            <input value={quietEnd} onChange={(e) => setQuietEnd(e.target.value)} placeholder="07:00" className={`${inputClass} mt-1 w-24 font-mono text-xs`} />
          </label>
        </div>
        <label className="flex items-center gap-2 self-end pb-2 text-xs text-zinc-300">
          <input type="checkbox" checked={details} onChange={(e) => setDetails(e.target.checked)} className="accent-amber-500" />
          Include what Breeze found (off: titles only)
        </label>
      </div>
      <p className="text-[11px] text-zinc-500">During quiet hours only urgent pushes (a goal needs you or stopped) get through.</p>
      <div className="flex flex-wrap justify-end gap-2">
        {n.has_ntfy_token && (
          <button type="button" onClick={() => save({ notify: { clear_ntfy_token: true } }, 'Token removed')} className={secondaryButton}>
            Remove token
          </button>
        )}
        <button type="button" disabled={!n.ntfy_url} onClick={onTest} className={secondaryButton}>
          Send test
        </button>
        <button
          type="button"
          onClick={async () => {
            const notify: Record<string, unknown> = { ntfy_url: url, quiet_start: quietStart, quiet_end: quietEnd, include_details: details };
            if (token.trim()) notify.ntfy_token = token.trim();
            if (await save({ notify }, 'Notifications saved')) setToken('');
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </section>
  );
}

function WorkerSettings({ state, save }: { state: BreezeState; save: Save }) {
  const [root, setRoot] = useState(state.settings.workspace_root);
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Sparkles className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Coding CLIs</h2>
      </div>
      <p className="text-xs text-zinc-400">
        Breeze can hand one-off jobs to coding CLIs you already have. They run on this machine, only inside the workspace folder.
      </p>
      <label className="block text-xs text-zinc-400">
        <span className="inline-flex items-center gap-1">
          <FolderTree className="h-3.5 w-3.5" />
          Workspace folder
        </span>
        <div className="mt-1 flex gap-2">
          <input value={root} onChange={(e) => setRoot(e.target.value)} className={`${inputClass} font-mono text-xs`} />
          <button
            type="button"
            disabled={root.trim() === state.settings.workspace_root}
            onClick={() => save({ workspace_root: root.trim() }, 'Workspace updated')}
            className={secondaryButton}
          >
            Save
          </button>
        </div>
      </label>
      <div className="space-y-2.5">
        {state.workers.map((w) => (
          <div key={w.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#0d0e11] p-3.5">
            <div>
              <div className="flex items-center gap-2">
                <span className={`h-2 w-2 rounded-full ${w.installed ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
                <span className="text-sm font-medium text-zinc-100">{w.name}</span>
                <span className="font-mono text-[11px] text-zinc-500">{w.installed ? 'installed' : 'not found'}</span>
              </div>
              <p className="mt-0.5 text-xs text-zinc-500">{w.description}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={w.timeout_minutes}
                onChange={(e) => save({ toggle_worker: { id: w.id, timeout_minutes: Number(e.target.value) } }, `${w.name} time limit updated`)}
                title="How long one job may run before Breeze stops it"
                className="rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-[11px] text-zinc-300"
              >
                {[...new Set([10, 30, 60, 120, 240, w.timeout_minutes])]
                  .sort((a, b) => a - b)
                  .map((m) => (
                    <option key={m} value={m}>
                      {m < 60 ? `${m} min` : `${m / 60} h`} limit
                    </option>
                  ))}
              </select>
              <select
                value={w.mode}
                onChange={(e) => save({ toggle_worker: { id: w.id, mode: e.target.value } })}
                className="rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 font-mono text-[11px] text-zinc-300"
              >
                <option value="read-only">read-only</option>
                <option value="plan">plan</option>
                <option value="accept-edits">accept-edits</option>
              </select>
              <button
                type="button"
                onClick={() => save({ toggle_worker: { id: w.id, require_approval: !w.require_approval } })}
                className={`rounded-lg border px-2.5 py-1 text-[11px] ${
                  w.require_approval ? 'border-amber-500/40 bg-amber-500/10 text-amber-300' : 'border-zinc-800 bg-zinc-900 text-zinc-400'
                }`}
                title="When Breeze delegates from chat"
              >
                {w.require_approval ? 'Ask first' : 'No approval'}
              </button>
              <button
                type="button"
                onClick={() => save({ toggle_worker: { id: w.id, enabled: !w.enabled } })}
                className={`rounded-lg px-3 py-1 text-xs font-semibold ${
                  w.enabled ? 'bg-emerald-500/20 text-emerald-300 ring-1 ring-emerald-500/40' : 'bg-zinc-800 text-zinc-400'
                }`}
              >
                {w.enabled ? 'On' : 'Off'}
              </button>
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}

function ConnectionSettings({ connection, onApply }: { connection: Connection; onApply: (url: string, token: string) => void }) {
  const [url, setUrl] = useState(connection.url);
  const [token, setToken] = useState(connection.token);
  return (
    <section className={`${cardClass} space-y-3 p-5`}>
      <div className="flex items-center gap-2">
        <Globe className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Connection</h2>
      </div>
      {connection.managed ? (
        <p className="text-xs text-zinc-400">
          The desktop app manages this connection to <code className="font-mono text-zinc-300">{connection.url}</code>.
        </p>
      ) : (
        <>
          <p className="text-xs text-zinc-400">
            The address of your Breeze server and its token. The token is in <code className="font-mono text-zinc-300">~/.breeze/token</code>{' '}
            on the machine running breezed, and breezed prints a sign-in link when it starts.
          </p>
          <div className="grid gap-3 sm:grid-cols-2">
            <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="http://127.0.0.1:8787" className={`${inputClass} font-mono text-xs`} />
            <input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Token" className={`${inputClass} font-mono text-xs`} />
          </div>
          <div className="flex justify-end">
            <button type="button" onClick={() => onApply(url, token)} className={secondaryButton}>
              Save and reconnect
            </button>
          </div>
        </>
      )}
    </section>
  );
}

export function SettingsView({
  state,
  connection,
  save,
  saveMemory,
  testNotify,
  applyConnection,
}: {
  state: BreezeState | null;
  connection: Connection;
  save: Save;
  saveMemory: (key: string, content: string) => Promise<boolean>;
  testNotify: () => void;
  applyConnection: (url: string, token: string) => void;
}) {
  return (
    <div className="flex-1 overflow-y-auto px-4 py-6">
      <div className="mx-auto max-w-3xl space-y-6">
        {state ? (
          <>
            <MemoryEditor state={state} onSave={saveMemory} />
            <ModelSettings key={`model-${state.settings.provider}`} state={state} save={save} />
            <NotifySettings state={state} save={save} onTest={testNotify} />
            <WorkerSettings state={state} save={save} />
          </>
        ) : (
          <p className="text-sm text-zinc-400">Connect to breezed to change settings.</p>
        )}
        <ConnectionSettings connection={connection} onApply={applyConnection} />
      </div>
    </div>
  );
}
