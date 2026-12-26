import { ChatGPTSettings } from '../components/ChatGPT';
import { Connections } from '../components/Connections';
import { ModelSheet } from '../components/ModelPicker';
import { Accounts } from '../components/Accounts';
import { agentHint, agentLimits, agentSetup, installedAgents, isAgent } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { useState } from 'react';
import { Cpu, FolderTree, Globe, Mic, Moon, Sparkles, Sun, SunMoon } from 'lucide-react';
import type { BreezeState } from '../lib/api';
import { setTheme, type Theme, useTheme } from '../lib/theme';
import type { Connection } from '../lib/connection';
import { NotificationSettings } from '../components/Notifications';
import { PhoneSettings } from '../components/Phone';
import { cardClass, inputClass, primaryButton, secondaryButton } from '../components/Cards';
import { Select } from '../components/Fields';

export type Save = (payload: Record<string, unknown>, message?: string) => Promise<boolean>;

function ModelSettings({ state, save }: { state: BreezeState; save: Save }) {
  const s = state.settings;
  const [orModel, setOrModel] = useState(s.openrouter_model);
  const [orKey, setOrKey] = useState('');
  const [localKey, setLocalKey] = useState('');
  const [localUrl, setLocalUrl] = useState(s.local_base_url);
  const [localModel, setLocalModel] = useState(s.local_model);
  const [name, setName] = useState(s.companion_name);
  const agents = installedAgents(state.workers);
  const [picker, setPicker] = useState('');
  const selectedAgent = agents.find((w) => w.id === picker);
  const providers = [
    { id: 'chatgpt', label: 'ChatGPT', sub: 'Use your plan' },
    { id: 'local', label: 'Local', sub: 'On your computer' },
    { id: 'openrouter', label: 'OpenRouter', sub: 'Use an API key' },
  ];
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Cpu className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Model</h2>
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
              className={`min-w-0 rounded-xl border px-2.5 py-3 text-left transition ${active ? 'border-primary/60 bg-primary/10' : 'border-line bg-page hover:border-edge'}`}
            >
              <div className={`text-sm font-medium ${active ? 'text-ink' : 'text-ink'}`}>{p.label}</div>
              <div className="text-xs text-faint">{p.sub}</div>
            </button>
          );
        })}
      </div>
      {agents.length > 0 && (
        <div className="space-y-3">
          <h3 className="text-sm font-medium">Installed agents</h3>
          <p className="text-xs leading-relaxed text-dim">
            {agentHint} {agentLimits}
          </p>
          {agents.map((w) => {
            const active = w.id === s.provider && w.chat;
            return (
              <div className="flex flex-wrap items-center gap-2" key={w.id}>
                <label className="flex flex-1 items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={!!w.chat}
                    onChange={(e) => save({ toggle_worker: { id: w.id, chat: e.target.checked } }, 'Chat access updated')}
                  />
                  <span>
                    Show {w.name} in chat
                    <span className="block text-xs text-dim">
                      {w.chat ? 'Switch models in the chat box or type /model.' : 'Enable to choose a model.'}
                    </span>
                  </span>
                </label>
                <button
                  type="button"
                  className={active ? 'text-xs text-accent' : secondaryButton}
                  disabled={!!active}
                  onClick={() => save(agentSetup(w.id), w.name + ' is the default')}
                >
                  {active ? 'Default' : 'Make default'}
                </button>
                {w.chat && (
                  <button type="button" className={secondaryButton + ' max-w-full'} onClick={() => setPicker(w.id)}>
                    <span className="truncate">{w.name} model · {w.chat_model === 'default' ? 'CLI default' : w.chat_model}</span>
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}
      {selectedAgent && (
        <ModelSheet
          open
          agent={selectedAgent.id}
          title={selectedAgent.name + ' default model'}
          current={{ provider: selectedAgent.id, model: selectedAgent.chat_model || 'default' }}
          onClose={() => setPicker('')}
          onPick={(m) => void save({ toggle_worker: { id: m.provider, chat_model: m.model } }, 'Default model updated')}
        />
      )}
      {isAgent(s.provider) && !agents.some((w) => w.id === s.provider && w.chat) && (
        <p className="text-accent">Your default agent is unavailable. Enable it or choose a different default.</p>
      )}
      {state.chatgpt &&
        (s.provider === 'chatgpt' || state.chatgpt.active || state.chatgpt.pending) &&
        (s.provider === 'chatgpt' ? (
          <ChatGPTSettings plan={state.chatgpt} selected />
        ) : (
          <details>
            <summary className="cursor-pointer text-xs text-dim">Manage connected ChatGPT account</summary>
            <ChatGPTSettings plan={state.chatgpt} selected={false} />
          </details>
        ))}
      {s.provider && !isAgent(s.provider) && (
        <label className="flex cursor-pointer items-start gap-3 border-t border-line pt-4 text-xs leading-relaxed text-dim">
          <input
            type="checkbox"
            className="mt-1"
            checked={!!s.ai_briefing}
            onChange={(e) => save({ ai_briefing: e.target.checked }, 'Today preferences saved')}
          />
          <span>
            <strong className="block text-sm font-medium text-ink">Generate a daily briefing for Today</strong>
            Use this provider for a short summary of shared tasks and chats with news. Breeze checks for changes from 8 am and when you open
            Today. Model usage applies. Private notes and local mail and calendar details stay on this device.
            {s.provider === 'chatgpt' && !state.chatgpt?.background && (
              <span className="mt-1 block text-accent">This needs “Let Breeze use your plan while you’re away” above.</span>
            )}
          </span>
        </label>
      )}
      <div className="grid gap-3 sm:grid-cols-2">
        {s.provider === 'openrouter' && (
          <>
            <label className="block text-xs text-dim">
              OpenRouter model
              <input
                value={orModel}
                onChange={(e) => setOrModel(e.target.value)}
                placeholder="google/gemini-2.5-flash"
                className={`${inputClass} mt-1 text-xs`}
              />
            </label>
            <label className="block text-xs text-dim">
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
            <label className="block text-xs text-dim">
              Local server URL
              <input
                value={localUrl}
                onChange={(e) => setLocalUrl(e.target.value)}
                placeholder="http://127.0.0.1:11434"
                className={`${inputClass} mt-1 font-mono text-xs`}
              />
            </label>
            <label className="block text-xs text-dim">
              Local model
              <input
                value={localModel}
                onChange={(e) => setLocalModel(e.target.value)}
                placeholder="qwen3:30b"
                className={`${inputClass} mt-1 font-mono text-xs`}
              />
            </label>
            <label className="block text-xs text-dim">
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
        <label className="block text-xs text-dim">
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

function WorkerSettings({ state, save }: { state: BreezeState; save: Save }) {
  const [root, setRoot] = useState(state.settings.workspace_root);
  return (
    <section className={`${cardClass} space-y-4 p-5`}>
      <div className="flex items-center gap-2">
        <Sparkles className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Coding CLIs</h2>
      </div>
      <p className="text-xs text-dim">
        Breeze starts jobs in your workspace. Each CLI runs under your user account with its own sign-in, permissions and usage limits. Only
        enable tools you trust.
      </p>
      <label className="block text-xs text-dim">
        Delegate substantial work
        <Select
          aria-label="Delegate substantial work"
          className="mt-1"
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
        </Select>
        <span className="block mt-1">
          Encourages Chat to hand off longer research, comparisons and coding early. Quick questions stay in Chat.
        </span>
      </label>
      <label className="block text-xs text-dim">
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
          <div key={w.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-line bg-page p-3.5">
            <div>
              <div className="flex items-center gap-2">
                <span className={`h-2 w-2 rounded-full ${w.installed ? 'bg-good' : 'bg-faint'}`} />
                <span className="text-sm font-medium text-ink">{w.name}</span>
                <span className="font-mono text-xs text-faint">{w.installed ? 'installed' : 'not found'}</span>
              </div>
              <p className="mt-0.5 text-xs text-faint">{w.description}</p>
              {w.installed && w.enabled && ['claude', 'codex'].includes(w.id) && (
                <label className="mt-2 flex items-start gap-2 text-xs text-dim">
                  <input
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
                <p className="mt-2 text-xs text-dim">
                  Install <code>{w.binary}</code> on the computer running Breeze. Sign in from the terminal and restart Breeze.
                </p>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={w.timeout_minutes}
                onChange={(e) =>
                  save({ toggle_worker: { id: w.id, timeout_minutes: Number(e.target.value) } }, `${w.name} time limit updated`)
                }
                title="How long one job may run before Breeze stops it"
                size="small"
              >
                {[...new Set([10, 30, 60, 120, 240, w.timeout_minutes])]
                  .sort((a, b) => a - b)
                  .map((m) => (
                    <option key={m} value={m}>
                      {m < 60 ? `${m} min` : `${m / 60} h`} limit
                    </option>
                  ))}
              </Select>
              <Select value={w.mode} onChange={(e) => save({ toggle_worker: { id: w.id, mode: e.target.value } })} size="small">
                <option value="read-only">read-only</option>
                <option value="plan">plan</option>
                <option value="accept-edits">accept-edits</option>
              </Select>
              <button
                type="button"
                onClick={() => save({ toggle_worker: { id: w.id, require_approval: !w.require_approval } })}
                className={`rounded-lg border px-2.5 py-1 text-xs ${
                  w.require_approval ? 'border-edge bg-active text-ink' : 'border-line bg-control text-dim'
                }`}
                title="When Breeze delegates from chat"
              >
                {w.require_approval ? 'Ask first' : 'No approval'}
              </button>
              <button
                type="button"
                onClick={() => save({ toggle_worker: { id: w.id, enabled: !w.enabled } })}
                className={`rounded-lg px-3 py-1 text-xs font-semibold ${
                  w.enabled ? 'bg-good/20 text-good ring-1 ring-good/40' : 'bg-active text-dim'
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
        <Globe className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Breeze server</h2>
      </div>
      <p className="text-xs text-dim">
        The address of your Breeze server and its token. The token is in <code className="font-mono text-soft">~/.breeze/token</code> on the
        machine running breezed, and breezed prints a sign-in link when it starts.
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
        <Mic className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Voice input</h2>
      </div>
      <p className="text-xs text-dim">
        Press the mic button or <kbd className="rounded bg-active px-1 py-0.5 font-mono text-xs">Alt+V</kbd> in Chat. Uses browser speech
        recognition when available, or point to any OpenAI-compatible <code>/v1/audio/transcriptions</code> server (such as local{' '}
        <code>whisper.cpp</code> or Faster-Whisper).
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-dim">
          Speech-to-text server URL (optional)
          <input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="http://127.0.0.1:8081"
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="block text-xs text-dim">
          Model (optional)
          <input
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder="whisper-1"
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="block text-xs text-dim">
          API key {v?.has_stt_api_key ? '(saved)' : '(optional)'}
          <input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={v?.has_stt_api_key ? '••••••••' : 'Optional'}
            className={`${inputClass} mt-1 font-mono text-xs`}
          />
        </label>
        <label className="flex items-center gap-2 self-end pb-2 text-xs text-soft">
          <input type="checkbox" checked={autoSend} onChange={(e) => setAutoSend(e.target.checked)} />
          Send automatically after transcription (off: review text first)
        </label>
      </div>
      <div className="flex flex-wrap justify-end gap-2">
        {v?.has_stt_api_key && (
          <button
            type="button"
            onClick={() => save({ voice: { clear_stt_api_key: true } }, 'Voice key removed')}
            className={secondaryButton}
          >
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
        <Globe className="h-4 w-4 text-dim" />
        <h2 className="text-base font-semibold text-ink">Web search</h2>
      </div>
      <label className="block text-xs text-dim">
        Search with
        <Select className="mt-1" value={mode} onChange={(e) => void save({ search: { mode: e.target.value } }, 'Web search updated')}>
          {searchModes.map((m) => (
            <option key={m.id} value={m.id} disabled={m.id === 'brave' && !saved}>
              {m.label}
              {m.id === 'brave' && !saved ? ' (add a key below)' : ''}
            </option>
          ))}
        </Select>
      </label>
      <p className="text-xs leading-relaxed text-dim">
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
        <label className="block min-w-52 flex-1 text-xs text-dim">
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
          <button
            type="button"
            className={secondaryButton}
            onClick={() => save({ search: { clear_brave_api_key: true } }, 'Brave key removed')}
          >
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

const themes: { id: Theme; label: string; icon: typeof Sun }[] = [
  { id: 'system', label: 'Automatic', icon: SunMoon },
  { id: 'light', label: 'Light', icon: Sun },
  { id: 'dark', label: 'Dark', icon: Moon },
];

function DesktopSettings({ version }: { version: string }) {
  const w = useWorkspace();
  const [stopped, setStopped] = useState(false);
  async function quit() {
    if (!confirm('Quit Breeze on this computer? Running tasks will stop and your phone will disconnect until you reopen Breeze.')) return;
    try {
      await w.client.quit();
      setStopped(true);
    } catch {
      w.notify('Could not quit Breeze. Try again on the host computer.');
    }
  }
  return (
    <section className={cardClass + ' flex flex-wrap items-center gap-3 p-5 text-sm'}>
      <div className="flex-1">
        <h2 className="font-semibold">Breeze Desktop · {version === 'development' ? 'Built from source' : version}</h2>
        <p className="mt-1 text-xs text-dim">Closing this tab keeps Breeze running for your phone.</p>
      </div>
      <a className="link" href="https://github.com/lukemuz/breeze/blob/main/docs/install.md#update" target="_blank" rel="noreferrer">
        How to update ↗
      </a>
      <button className={secondaryButton} onClick={quit}>
        Quit Breeze
      </button>
      {stopped && (
        <div className="fixed inset-0 z-50 grid place-items-center bg-page p-6 text-ink" role="status">
          Breeze has stopped. You can close this tab.
        </div>
      )}
    </section>
  );
}

function Appearance() {
  const current = useTheme();
  return (
    <section className={`${cardClass} space-y-3 p-5`} aria-label="Appearance">
      <h2 className="text-base font-semibold text-ink">Appearance</h2>
      <div className="flex rounded-xl border border-line bg-well p-1">
        {themes.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            aria-pressed={current === id}
            onClick={() => setTheme(id)}
            className={
              'flex min-h-9 min-w-0 flex-1 items-center justify-center gap-1.5 rounded-lg px-1.5 text-xs font-medium ' +
              (current === id ? 'bg-raised text-ink shadow-sm shadow-shade' : 'text-dim hover:text-ink')
            }
          >
            <Icon size={15} className="shrink-0" /> {label}
          </button>
        ))}
      </div>
      <p className="text-xs text-faint">Automatic follows this device’s own setting. Your choice only changes this device.</p>
    </section>
  );
}

export function SettingsView({
  state,
  connection,
  save,
  applyConnection,
}: {
  state: BreezeState | null;
  connection: Connection;
  save: Save;
  applyConnection: (url: string, token: string) => void;
}) {
  return (
    <div className="flex-1 overflow-y-auto px-4 py-6">
      <div className="mx-auto max-w-3xl space-y-6">
        {state?.device ? (
          <>
            <div className="text-sm">Signed in on {state.device}. Manage models, connections and devices on the desktop.</div>
            <NotificationSettings state={state} save={save} />
            <button className={secondaryButton} onClick={() => applyConnection(connection.url, '')}>
              Sign out of Breeze
            </button>
          </>
        ) : state ? (
          <>
            <ModelSettings key={`model-${state.settings.provider}`} state={state} save={save} />
            <SearchSettings state={state} save={save} />
            <PhoneSettings state={state} save={save} />
            <NotificationSettings state={state} save={save} />
            <Connections state={state} />
            <details>
              <summary className="cursor-pointer px-1 text-sm text-soft">Local calendar and mail</summary>
              <Accounts />
            </details>
            <VoiceSettings state={state} save={save} />
            <WorkerSettings state={state} save={save} />
          </>
        ) : (
          <p className="text-sm text-dim">Connect to breezed to change settings.</p>
        )}
        <Appearance />
        {state?.desktop_version && !state.device && location.hostname === '127.0.0.1' && (
          <DesktopSettings version={state.desktop_version} />
        )}
        {state && !state.device && <ConnectionSettings connection={connection} onApply={applyConnection} />}
      </div>
    </div>
  );
}
