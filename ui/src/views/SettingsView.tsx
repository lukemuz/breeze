import { ChatGPTSettings } from '../components/ChatGPT';
import { Connections } from '../components/Connections';
import { Accounts } from '../components/Accounts';
import { useState } from 'react';
import { BellRing, Cpu, FolderTree, Globe, Mic, Sparkles } from 'lucide-react';
import type { BreezeState } from '../lib/api';
import type { Connection } from '../lib/connection';
import { isSelfHostedTopic } from '../lib/notify';
import { cardClass, inputClass, primaryButton, secondaryButton } from '../components/Cards';

type Save = (payload: Record<string, unknown>, message?: string) => Promise<boolean>;

function ModelSettings({ state, save }: { state: BreezeState; save: Save }) {
  const s = state.settings;
  const [orModel, setOrModel] = useState(s.openrouter_model);
  const [orKey, setOrKey] = useState('');
  const [localKey, setLocalKey] = useState('');
  const [localUrl, setLocalUrl] = useState(s.local_base_url);
  const [localModel, setLocalModel] = useState(s.local_model);
  const [name, setName] = useState(s.companion_name);
  const providers = [
    { id: 'chatgpt', label: 'ChatGPT', sub: 'Use your plan' },
    { id: 'local', label: 'Local', sub: 'On your computer' },
    { id: 'openrouter', label: 'OpenRouter', sub: 'Use an API key' },
  ];
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Cpu className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Model</h2>
        <button
          type="button"
          className={'ml-auto text-xs ' + (s.provider === 'mock' ? 'text-amber-300' : 'text-zinc-400 hover:text-zinc-200')}
          onClick={() => save({ provider: 'mock' }, 'Switched to Demo')}
        >
          {s.provider === 'mock' ? 'Demo mode · scripted replies' : 'Try Demo'}
        </button>
      </div>
      <div className="grid grid-cols-3 gap-2">
        {providers.map((p) => {
          const active = s.provider === p.id;
          return (
            <button
              key={p.id}
              type="button"
              aria-pressed={active}
              onClick={() => save({ provider: p.id }, `Switched to ${p.label}`)}
              className={`min-w-0 rounded-xl border px-2.5 py-3 text-left transition ${active ? 'border-amber-500/60 bg-amber-500/10' : 'border-zinc-800 bg-[#0d0e11] hover:border-zinc-700'}`}
            >
              <div className={`text-sm font-medium ${active ? 'text-amber-200' : 'text-zinc-200'}`}>{p.label}</div>
              <div className="text-[11px] text-zinc-500">{p.sub}</div>
            </button>
          );
        })}
      </div>
      {state.chatgpt &&
        (s.provider === 'chatgpt' || state.chatgpt.active || state.chatgpt.pending) &&
        (s.provider === 'chatgpt' ? (
          <ChatGPTSettings plan={state.chatgpt} selected />
        ) : (
          <details>
            <summary className="cursor-pointer text-xs text-zinc-400">Manage connected ChatGPT account</summary>
            <ChatGPTSettings plan={state.chatgpt} selected={false} />
          </details>
        ))}
      {s.provider !== 'mock' && (
        <label className="flex cursor-pointer items-start gap-3 border-t border-white/5 pt-4 text-xs leading-relaxed text-zinc-400">
          <input
            type="checkbox"
            className="mt-1 accent-amber-400"
            checked={!!s.ai_briefing}
            onChange={(e) => save({ ai_briefing: e.target.checked }, 'Today preferences saved')}
          />
          <span>
            <strong className="block text-sm font-medium text-zinc-100">Generate a daily briefing for Today</strong>
            Use this provider for a short summary of shared tasks and goals visible in Chat. Breeze checks for changes from 8 am
            and when you open Today. Model usage applies. Private notes and local mail and calendar details stay on this device.
            {s.provider === 'chatgpt' && !state.chatgpt?.background && (
              <span className="mt-1 block text-amber-200">Automatic generation requires ChatGPT background access for goals.</span>
            )}
          </span>
        </label>
      )}
      <div className="grid gap-3 sm:grid-cols-2">
        {s.provider === 'openrouter' && (
          <>
            <label className="block text-xs text-zinc-400">
              OpenRouter model
              <input
                value={orModel}
                onChange={(e) => setOrModel(e.target.value)}
                placeholder="google/gemini-2.5-flash"
                className={`${inputClass} mt-1 text-xs`}
              />
            </label>
            <label className="block text-xs text-zinc-400">
              OpenRouter API key {s.has_openrouter_api_key ? '(saved)' : '(not set)'}
              <input
                type="password"
                value={orKey}
                onChange={(e) => setOrKey(e.target.value)}
                placeholder={s.has_openrouter_api_key ? '••••••••' : 'sk-or-v1-…'}
                className={`${inputClass} mt-1 text-xs`}
              />
            </label>
          </>
        )}
        {s.provider === 'local' && (
          <>
            <label className="block text-xs text-zinc-400">
              Local server URL
              <input
                value={localUrl}
                onChange={(e) => setLocalUrl(e.target.value)}
                placeholder="http://127.0.0.1:11434"
                className={`${inputClass} mt-1 font-mono text-xs`}
              />
            </label>
            <label className="block text-xs text-zinc-400">
              Local model
              <input
                value={localModel}
                onChange={(e) => setLocalModel(e.target.value)}
                placeholder="qwen3:30b"
                className={`${inputClass} mt-1 font-mono text-xs`}
              />
            </label>
            <label className="block text-xs text-zinc-400">
              Local API key {s.has_local_api_key ? '(saved)' : '(optional)'}
              <input
                type="password"
                value={localKey}
                onChange={(e) => setLocalKey(e.target.value)}
                placeholder={s.has_local_api_key ? '••••••••' : 'Optional'}
                className={inputClass + ' mt-1 text-xs'}
              />
              {s.has_local_api_key && localUrl.trim() !== s.local_base_url && 'Changing the server clears the previous key.'}
            </label>
          </>
        )}
        <label className="block text-xs text-zinc-400">
          Assistant name
          <input value={name} onChange={(e) => setName(e.target.value)} className={`${inputClass} mt-1 text-xs`} />
        </label>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {s.provider === 'local' && s.has_local_api_key && (
          <button
            type="button"
            className={secondaryButton}
            onClick={() => window.confirm('Remove the saved local key?') && save({ clear_local_api_key: true }, 'Key removed')}
          >
            Remove key
          </button>
        )}
        {s.provider === 'openrouter' && s.has_openrouter_api_key && (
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
            const payload: Record<string, unknown> = {
              ...(s.provider === 'openrouter' ? { openrouter_model: orModel } : {}),
              ...(s.provider === 'local' ? { local_base_url: localUrl, local_model: localModel } : {}),
              companion_name: name,
            };
            if (orKey.trim()) payload.openrouter_api_key = orKey.trim();
            if (localKey.trim()) payload.local_api_key = localKey.trim();
            if (await save(payload)) {
              setOrKey('');
              setLocalKey('');
            }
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
  const [appUrl, setAppUrl] = useState(n.app_url || '');
  const [quietStart, setQuietStart] = useState(n.quiet_start);
  const [quietEnd, setQuietEnd] = useState(n.quiet_end);
  const [details, setDetails] = useState(n.include_details);
  const validTopic = isSelfHostedTopic(url);
  const invalidTopic = !!url.trim() && !validTopic;
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <BellRing className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Phone notifications</h2>
      </div>
      <p className="text-xs text-zinc-400">
        For phone alerts, subscribe to a topic on your own ntfy server and enter its URL below.
        Public ntfy is disabled. Clear the URL and save to turn off phone alerts.
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-zinc-400">
          Self-hosted ntfy topic URL
          <input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://push.example.org/breeze"
            aria-invalid={invalidTopic}
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
          {invalidTopic && <span className="text-amber-400">Enter a full topic URL on your own ntfy server.</span>}
        </label>
        <label className="block text-xs text-zinc-400">
          Access token {n.has_ntfy_token ? '(saved)' : '(optional)'}
          {n.has_ntfy_token && url.trim() !== n.ntfy_url && ' · Changing the URL clears the previous token.'}
          <input
            type="password"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder={n.has_ntfy_token ? '••••••••' : 'tk_…'}
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="block text-xs text-zinc-400 sm:col-span-2">
          App URL for notification tap links (optional)
          <input
            value={appUrl}
            onChange={(e) => setAppUrl(e.target.value)}
            placeholder="https://breeze.tailnet.ts.net"
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <div className="flex items-end gap-2 text-xs text-zinc-400">
          <label className="block">
            Quiet from
            <input
              value={quietStart}
              onChange={(e) => setQuietStart(e.target.value)}
              placeholder="22:00"
              className={`${inputClass} mt-1 w-24 font-mono text-xs`}
            />
          </label>
          <label className="block">
            until
            <input
              value={quietEnd}
              onChange={(e) => setQuietEnd(e.target.value)}
              placeholder="07:00"
              className={`${inputClass} mt-1 w-24 font-mono text-xs`}
            />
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
        <button type="button" disabled={!validTopic || url.trim() !== n.ntfy_url || !!token.trim()} onClick={onTest} className={secondaryButton}>
          Send test
        </button>
        <button
          type="button"
          disabled={invalidTopic}
          onClick={async () => {
            const notify: Record<string, unknown> = {
              ntfy_url: url,
              app_url: appUrl,
              quiet_start: quietStart,
              quiet_end: quietEnd,
              include_details: details,
            };
            if (validTopic && token.trim()) notify.ntfy_token = token.trim();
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
        Breeze starts jobs in your workspace. Each CLI runs under your user account with its own sign-in, permissions and usage limits. Only
        enable tools you trust.
      </p>
      <label className="block text-xs text-zinc-400">
        Delegate substantial work
        <select
          aria-label="Delegate substantial work"
          className={inputClass + ' mt-1'}
          value={state.settings.preferred_worker || ''}
          onChange={(e) => save({ preferred_worker: e.target.value }, 'Delegation preference saved')}
        >
          <option value="">Let Breeze decide</option>
          {state.workers
            .filter((w) => w.installed && w.enabled)
            .map((w) => (
              <option key={w.id} value={w.id}>
                Prefer {w.name}
              </option>
            ))}
        </select>
        <span className="block mt-1">
          Encourages Chat to hand off longer research, comparisons and coding early. Quick questions stay in Chat.
        </span>
      </label>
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
          <div
            key={w.id}
            className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-zinc-800 bg-[#0d0e11] p-3.5"
          >
            <div>
              <div className="flex items-center gap-2">
                <span className={`h-2 w-2 rounded-full ${w.installed ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
                <span className="text-sm font-medium text-zinc-100">{w.name}</span>
                <span className="font-mono text-[11px] text-zinc-500">{w.installed ? 'installed' : 'not found'}</span>
              </div>
              <p className="mt-0.5 text-xs text-zinc-500">{w.description}</p>
              {w.installed && w.enabled && ['claude', 'codex'].includes(w.id) && (
                <label className="mt-2 flex items-start gap-2 text-xs text-zinc-400">
                  <input
                    className="accent-amber-400"
                    aria-label={'Allow ' + w.name + ' to request Breeze reads'}
                    type="checkbox"
                    checked={!!w.share_reads}
                    onChange={(e) => save({ toggle_worker: { id: w.id, share_reads: e.target.checked } }, 'Worker tool access updated')}
                  />
                  <span>
                    Allow requests for Breeze tools · read only
                    {w.share_reads && (
                      <span className="block mt-1">
                        Review each job’s tools before sharing. The CLI can query them until that job ends. Results go to its provider.
                      </span>
                    )}
                  </span>
                </label>
              )}
              {!w.installed && (
                <p className="mt-2 text-xs text-zinc-400">
                  Install <code>{w.binary}</code> on the computer running Breeze. Sign in from the terminal and restart Breeze.
                </p>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={w.timeout_minutes}
                onChange={(e) =>
                  save({ toggle_worker: { id: w.id, timeout_minutes: Number(e.target.value) } }, `${w.name} time limit updated`)
                }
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
        <h2 className="text-base font-semibold text-zinc-100">Breeze server</h2>
      </div>
      {connection.managed ? (
        <p className="text-xs text-zinc-400">
          The desktop app manages this connection to <code className="font-mono text-zinc-300">{connection.url}</code>.
        </p>
      ) : (
        <>
          <p className="text-xs text-zinc-400">
            The address of your Breeze server and its token. The token is in{' '}
            <code className="font-mono text-zinc-300">~/.breeze/token</code> on the machine running breezed, and breezed prints a sign-in
            link when it starts.
          </p>
          <div className="grid gap-3 sm:grid-cols-2">
            <input
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="http://127.0.0.1:8787"
              className={`${inputClass} font-mono text-xs`}
            />
            <input
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="Token"
              className={`${inputClass} font-mono text-xs`}
            />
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

function VoiceSettings({ state, save }: { state: BreezeState; save: Save }) {
  const v = state.settings.voice;
  const [url, setUrl] = useState(v?.stt_base_url || '');
  const [model, setModel] = useState(v?.stt_model || '');
  const [key, setKey] = useState('');
  const [autoSend, setAutoSend] = useState(!!v?.auto_send);
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Mic className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Voice input</h2>
      </div>
      <p className="text-xs text-zinc-400">
        Press the mic button or <kbd className="rounded bg-zinc-800 px-1 py-0.5 font-mono text-[11px]">Alt+V</kbd> in Chat. Uses browser
        speech recognition when available, or point to any OpenAI-compatible <code>/v1/audio/transcriptions</code> server (such as local{' '}
        <code>whisper.cpp</code> or Faster-Whisper).
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-zinc-400">
          Speech-to-text server URL (optional)
          <input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="http://127.0.0.1:8081"
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="block text-xs text-zinc-400">
          Model (optional)
          <input
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder="whisper-1"
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="block text-xs text-zinc-400">
          API key {v?.has_stt_api_key ? '(saved)' : '(optional)'}
          <input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={v?.has_stt_api_key ? '••••••••' : 'Optional'}
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="flex items-center gap-2 self-end pb-2 text-xs text-zinc-300">
          <input type="checkbox" checked={autoSend} onChange={(e) => setAutoSend(e.target.checked)} className="accent-amber-500" />
          Send automatically after transcription (off: review text first)
        </label>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {v?.has_stt_api_key && (
          <button type="button" onClick={() => save({ voice: { clear_stt_api_key: true } }, 'Voice key removed')} className={secondaryButton}>
            Remove key
          </button>
        )}
        <button
          type="button"
          onClick={async () => {
            const voice: Record<string, unknown> = {
              stt_base_url: url,
              stt_model: model,
              auto_send: autoSend,
            };
            if (key.trim()) voice.stt_api_key = key.trim();
            if (await save({ voice }, 'Voice settings saved')) setKey('');
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </section>
  );
}

const searchModes = [
  { id: '', label: 'Automatic (recommended)' },
  { id: 'exa', label: 'Exa' },
  { id: 'brave', label: 'Brave' },
  { id: 'off', label: 'Off' },
];

function SearchSettings({ state, save }: { state: BreezeState; save: Save }) {
  const { mode, has_brave_key: saved } = state.settings.search;
  const [key, setKey] = useState('');
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Globe className="h-4 w-4 text-amber-400" />
        <h2 className="text-base font-semibold text-zinc-100">Web search</h2>
      </div>
      <label className="block text-xs text-zinc-400">
        Search with
        <select
          className={`${inputClass} mt-1`}
          value={mode}
          onChange={(e) => void save({ search: { mode: e.target.value } }, 'Web search updated')}
        >
          {searchModes.map((m) => (
            <option key={m.id} value={m.id} disabled={m.id === 'brave' && !saved}>
              {m.label}
              {m.id === 'brave' && !saved ? ' (add a key below)' : ''}
            </option>
          ))}
        </select>
      </label>
      <p className="text-xs leading-relaxed text-zinc-400">
        {mode === ''
          ? 'ChatGPT and OpenRouter models use their own search. OpenRouter charges your account for each search. Local models use ' +
            (saved ? 'Brave.' : 'Exa’s free service, which has a usage limit.')
          : mode === 'off'
            ? 'Breeze answers without searching. It can still open links.'
            : 'Every model searches with ' + (mode === 'exa' ? 'Exa’s free service, which has a usage limit.' : 'your Brave account.')}
        {mode !== 'off' && ' The search service receives the search terms.'}
      </p>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={async (e) => {
          e.preventDefault();
          if (key.trim() && (await save({ search: { brave_api_key: key.trim() } }, 'Brave key saved'))) setKey('');
        }}
      >
        <label className="block min-w-52 flex-1 text-xs text-zinc-400">
          Brave Search API key {saved ? '(saved)' : '(optional)'}
          <input
            type="password"
            autoComplete="off"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={saved ? '••••••••' : 'From api-dashboard.search.brave.com'}
            className={`${inputClass} mt-1 text-xs`}
          />
        </label>
        {saved && (
          <button type="button" className={secondaryButton} onClick={() => save({ search: { clear_brave_api_key: true } }, 'Brave key removed')}>
            Remove key
          </button>
        )}
        <button className={primaryButton} disabled={!key.trim()}>
          Save key
        </button>
      </form>
    </section>
  );
}

export function SettingsView({
  state,
  connection,
  save,
  testNotify,
  applyConnection,
}: {
  state: BreezeState | null;
  connection: Connection;
  save: Save;
  testNotify: () => void;
  applyConnection: (url: string, token: string) => void;
}) {
  return (
    <div className="flex-1 overflow-y-auto px-4 py-6">
      <div className="mx-auto max-w-3xl space-y-6">
        {state ? (
          <>
            <ModelSettings key={`model-${state.settings.provider}`} state={state} save={save} />
            <SearchSettings state={state} save={save} />
            <Connections state={state} />
            <details>
              <summary className="cursor-pointer px-1 text-sm text-zinc-300">Local calendar and mail</summary>
              <Accounts />
            </details>
            <NotifySettings state={state} save={save} onTest={testNotify} />
            <VoiceSettings state={state} save={save} />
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
