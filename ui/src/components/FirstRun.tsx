import { useState } from 'react';
import { ArrowLeft, ChevronRight, Cpu, MessagesSquare, Shuffle } from 'lucide-react';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { inputClass, primaryButton } from './Cards';
import { ChatGPTSettings } from './ChatGPT';
import { Sheet } from './Sheet';
import { PaperPlane } from './Welcome';

const choices = [
  { id: 'chatgpt', title: 'ChatGPT', hint: 'Sign in with your plan', Icon: MessagesSquare },
  { id: 'openrouter', title: 'OpenRouter', hint: 'Choose from many models with one key', Icon: Shuffle },
  { id: 'local', title: 'Local model', hint: 'Connect Ollama or another model server', Icon: Cpu },
];

export function FirstRun() {
  const { state, client, refresh } = useWorkspace();
  const [closed, setClosed] = useState(false);
  const [choice, setChoice] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  if (
    !state?.desktop_version ||
    state.device ||
    closed ||
    state.settings.provider !== 'openrouter' ||
    state.settings.has_openrouter_api_key ||
    state.threads?.some((t) => !t.empty)
  )
    return null;
  const { settings: s, chatgpt } = state;
  const pick = (id: string) => {
    setChoice(id);
    setProblem('');
  };
  async function start(provider: string, fields = {}) {
    setBusy(true);
    setProblem('');
    try {
      await client.updateSettings({ provider, ...fields });
      refresh();
      setClosed(true);
    } catch (e) {
      setProblem(errorMessage(e, 'Could not save your choice.'));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Sheet open title={choices.find((c) => c.id === choice)?.title ?? 'Welcome to Breeze'} onClose={() => setClosed(true)}>
      <div className="space-y-4 overflow-y-auto px-1 pb-3">
        {!choice ? (
          <>
            <div className="text-center">
              <PaperPlane />
              <h3 className="text-xl font-semibold">Where would you like to start?</h3>
              <p className="mt-1 text-sm text-dim">Your chats live on this computer. Switch models anytime.</p>
            </div>
            <div className="grid gap-2">
              {choices.map(({ id, title, hint, Icon }) => (
                <button
                  key={id}
                  className="flex items-center gap-3 rounded-xl border border-line p-3 text-left hover:border-primary/50 hover:bg-hover"
                  onClick={() => pick(id)}
                >
                  <Icon size={19} className="text-accent" />
                  <span className="flex-1 font-medium">
                    {title}
                    <span className="block text-xs font-normal text-dim">{hint}</span>
                  </span>
                  <ChevronRight size={16} className="text-dim" />
                </button>
              ))}
            </div>
            <button className={primaryButton + ' w-full'} disabled={busy} onClick={() => void start('mock')}>
              Try the demo without an account
            </button>
            <p className="text-center text-xs text-dim">Demo replies are scripted. Connect a model later in Settings.</p>
          </>
        ) : (
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              void start(choice, Object.fromEntries(new FormData(e.currentTarget)));
            }}
          >
            <button type="button" className="flex items-center gap-2 text-dim" onClick={() => pick('')}>
              <ArrowLeft size={15} /> All options
            </button>
            {choice === 'chatgpt' && chatgpt && <ChatGPTSettings plan={chatgpt} selected={false} />}
            {choice === 'openrouter' && (
              <>
                <a href="https://openrouter.ai/keys" target="_blank" rel="noreferrer" className="link">
                  Get an OpenRouter key ↗
                </a>
                <label className="block">
                  API key
                  <input required type="password" name="openrouter_api_key" placeholder="sk-or-v1-…" className={inputClass + ' mt-1'} />
                </label>
                <label className="block">
                  Starting model
                  <input required name="openrouter_model" defaultValue={s.openrouter_model} className={inputClass + ' mt-1'} />
                </label>
              </>
            )}
            {choice === 'local' && (
              <>
                <label className="block">
                  Server URL
                  <input required type="url" name="local_base_url" defaultValue={s.local_base_url} className={inputClass + ' mt-1'} />
                </label>
                <label className="block">
                  Installed model
                  <input required name="local_model" defaultValue={s.local_model} className={inputClass + ' mt-1'} />
                </label>
                <label className="block">
                  API key (optional)
                  <input type="password" name="local_api_key" className={inputClass + ' mt-1'} />
                </label>
              </>
            )}
            <button type="submit" disabled={busy || (choice === 'chatgpt' && !chatgpt?.active)} className={primaryButton + ' w-full'}>
              Start chatting
            </button>
          </form>
        )}
        {problem && (
          <p role="alert" className="text-accent">
            {problem}
          </p>
        )}
      </div>
    </Sheet>
  );
}
