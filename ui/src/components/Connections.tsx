import { googleSetup, openSignIn } from '../lib/signin';
import { useEffect, useState } from 'react';
import { CalendarDays, Check, ChevronDown, Github, Globe, Mail, Search } from 'lucide-react';
import type { BreezeState, ServiceConnection } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { cardClass, inputClass, primaryButton, secondaryButton } from './Cards';
import { LocalTools } from './ToolPicker';

const icons: Record<string, typeof Mail> = { gmail: Mail, calendar: CalendarDays, github: Github, exa: Globe };
function ServiceDetails({ item, state, close }: { item: ServiceConnection; state: BreezeState; close: () => void }) {
  const w = useWorkspace();
  const [drafts, setDrafts] = useState(false);
  const [useToken, setUseToken] = useState(item.oauth === 'github' && !item.configured);
  const [token, setToken] = useState('');
  const [client, setClient] = useState<{ client_id: string; client_secret: string }>();
  const [link, setLink] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const server = state.mcp?.find((s) => s.remote && s.id === '@' + item.id);
  const goals = state.goals.filter((g) => g.mcp?.some((id) => server?.tools.some((t) => t.id === id)));
  const oauth = !!item.oauth && !useToken;
  const needsClient = oauth && !item.configured;
  const pending = item.pending || !!link;
  const connected = !!item.revision;
  const provider = item.oauth === 'github' ? 'GitHub' : 'Google';
  const canConnect = (!useToken || !!token.trim()) && (!needsClient || !!client);
  const chooseClient = async (file?: File) => {
    setProblem('');
    setClient(undefined);
    if (!file) return;
    try {
      if (file.size > 16384) throw Error();
      const config = JSON.parse(await file.text());
      const app = config.installed || config.web;
      if (typeof app?.client_id !== 'string' || typeof app?.client_secret !== 'string' || !app.client_id || !app.client_secret)
        throw Error();
      setClient({ client_id: app.client_id, client_secret: app.client_secret });
    } catch {
      setProblem('Choose an OAuth client JSON file downloaded from Google Cloud.');
    }
  };
  const launch = async (url: string) => {
    try {
      await openSignIn(url);
    } catch {
      setProblem('Could not open the system browser. Check your default browser and try again.');
    }
  };
  const submit = async () => {
    setBusy(true);
    setProblem('');
    try {
      const action = connected || pending ? 'disconnect' : 'connect';
      const result = await w.client.connection(
        item,
        action,
        action === 'disconnect' ? {} : { ...client, token: useToken ? token.trim() : undefined, drafts },
      );
      if (result.authorize) {
        setLink(result.authorize);
        setClient(undefined);
        if (window.__BREEZE_CONNECTION__) {
          await launch(result.authorize);
        }
      } else {
        w.notify(connected ? 'Disconnected ' + item.name : pending ? 'Sign-in cancelled' : item.name + ' connected');
        close();
      }
    } catch (e) {
      setProblem(errorMessage(e, 'Could not update connection'));
    } finally {
      setBusy(false);
      setToken('');
      w.refresh();
    }
  };
  useEffect(() => {
    if (item.pending || !item.problem) return;
    setLink('');
  }, [item.pending, item.problem]);
  const label = connected ? 'Disconnect' : pending ? 'Cancel sign-in' : oauth ? 'Start sign-in' : 'Connect ' + item.name;
  return (
    <div className="ml-0 space-y-3 pb-4 text-xs leading-relaxed text-zinc-400 sm:ml-12">
      {connected ? (
        <>
          <p className="text-zinc-200">
            {item.account || 'Exa public search'} · {item.drafts ? 'Read and propose drafts' : 'Read only'}
          </p>
          <p>{server?.tools.map((t) => t.name.replaceAll('_', ' ')).join(' · ')}</p>
          <p>
            Disconnecting stops new calls and removes the saved connection.{' '}
            {goals.length > 0
              ? 'Review access on ' + goals.length + ' linked goal' + (goals.length === 1 ? '' : 's') + ' before the next check.'
              : ''}{' '}
            Previous results stay in history.
          </p>
        </>
      ) : pending ? (
        <>
          <p>Finish sign-in in your browser on the computer running Breeze. The connection appears here after approval.</p>
          {link && (
            <button type="button" className={primaryButton} onClick={() => void launch(link)}>
              Continue with {provider} ↗
            </button>
          )}
        </>
      ) : (
        <>
          <p>
            {item.oauth
              ? 'Your chats will be able to read from this account.'
              : 'Chats already search the web with the setting above. Connect Exa here if you want to give it to a goal.'}{' '}
            Your selected model sees tool results. Scheduled goals need a separate grant.
          </p>
          {item.id === 'gmail' && (
            <label className="flex items-start gap-2 text-zinc-200">
              <input className="mt-0.5 accent-amber-400" type="checkbox" checked={drafts} onChange={(e) => setDrafts(e.target.checked)} />
              Allow creating drafts after review. Breeze cannot send mail through this connection.
            </label>
          )}
          {item.oauth === 'github' && item.configured && (
            <label className="flex gap-2">
              <input type="checkbox" checked={useToken} onChange={(e) => setUseToken(e.target.checked)} />
              Use a fine-grained token for private repositories
            </label>
          )}
          {useToken && (
            <>
              <p>Choose a GitHub token with read access only to the repositories you need.</p>
              <input
                className={inputClass}
                aria-label="GitHub token"
                type="password"
                autoComplete="off"
                placeholder="Fine-grained access token"
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
            </>
          )}
          {needsClient && (
            <>
              <p>
                For personal setup,{' '}
                <a
                  className="text-amber-300 underline"
                  href={googleSetup}
                  target="_blank"
                  rel="noreferrer"
                  onClick={(event) => {
                    if (window.__BREEZE_CONNECTION__) {
                      event.preventDefault();
                      void launch(googleSetup);
                    }
                  }}
                >
                  create a Google desktop OAuth client
                </a>{' '}
                for an AI agent and enable the Workspace MCP service. Choose the downloaded credentials file. Breeze uses it to sign you in.
              </p>
              <input
                type="file"
                aria-label="Google OAuth client"
                accept=".json,application/json"
                className="block max-w-full file:mr-2 file:rounded-lg file:bg-zinc-800 file:p-2 file:text-zinc-200"
                onChange={(e) => void chooseClient(e.target.files?.[0])}
              />
            </>
          )}
          {item.id === 'github' && !useToken && <p>OAuth requests profile access for public repositories.</p>}
        </>
      )}
      {(problem || item.problem) && (
        <p role="alert" className="text-rose-300">
          {problem || item.problem}
        </p>
      )}
      <button
        type="button"
        className={connected || pending ? secondaryButton : primaryButton}
        disabled={busy || (!connected && !pending && !canConnect)}
        onClick={() => void submit()}
      >
        {busy ? 'Working…' : label}
      </button>
    </div>
  );
}

export function Connections({ state }: { state: BreezeState }) {
  const w = useWorkspace();
  const [filter, setFilter] = useState('');
  const [expanded, setExpanded] = useState('');
  const all = state.connections ?? [];
  const items = all.filter((s) => [s.name, s.description, s.account || ''].join(' ').toLowerCase().includes(filter.trim().toLowerCase()));
  const pending = all.some((s) => s.pending);
  useEffect(() => {
    if (!pending) return;
    const timer = window.setInterval(() => w.refresh(), 3000);
    return () => window.clearInterval(timer);
  }, [pending, w.refresh]);
  return (
    <section className={cardClass} aria-label="Connections">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-2">
        <h2 className="text-sm font-semibold text-zinc-100">Connections</h2>
        <label className="flex items-center gap-2 rounded-lg border border-zinc-800 bg-black/20 px-2 py-1.5 text-xs text-zinc-400">
          <Search size={13} />
          <input
            aria-label="Find a service"
            placeholder="Find a service"
            className="w-32 bg-transparent outline-none"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </label>
      </div>
      <div className="divide-y divide-white/[.065]">
        {items.map((item) => {
          const Icon = icons[item.id] || Globe;
          const open = expanded === item.id;
          const status = item.problem ? 'Needs attention' : item.pending ? 'Signing in…' : item.revision ? 'Connected' : 'Connect';
          return (
            <div key={item.id}>
              <button
                type="button"
                aria-expanded={open}
                className="group flex w-full items-center gap-3 py-3 text-left"
                onClick={() => {
                  setExpanded(open ? '' : item.id);
                  if (!open) w.refresh();
                }}
              >
                <span className="grid size-9 shrink-0 place-items-center rounded-xl border border-white/5 bg-white/[.035] text-zinc-300 group-hover:text-amber-300">
                  <Icon size={17} />
                </span>
                <span className="min-w-0 grow">
                  <span className="block text-sm font-medium text-zinc-100">{item.name}</span>
                  <span className="block truncate text-xs text-zinc-400">{item.account || item.description}</span>
                </span>
                <span
                  className={'flex items-center gap-1 text-xs ' + (item.revision && !item.problem ? 'text-emerald-300' : 'text-amber-300')}
                >
                  {item.revision && !item.problem && <Check size={13} />}
                  {status}
                  <ChevronDown size={14} className={open ? 'rotate-180' : ''} />
                </span>
              </button>
              {open && <ServiceDetails key={item.revision} state={state} item={item} close={() => setExpanded('')} />}
            </div>
          );
        })}
        {!items.length && (
          <p className="py-4 text-xs text-zinc-400">{filter ? 'No matching service.' : 'Connection directory unavailable.'}</p>
        )}
      </div>
      {!filter && <LocalTools state={state} />}
    </section>
  );
}
