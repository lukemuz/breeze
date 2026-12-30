import { useEffect, useState } from 'react';
import { Check, Search, Star } from 'lucide-react';
import type { ModelChoice, ModelOption } from '../lib/api';
import { errorMessage } from '../lib/format';
import { modelGroups, modelKey, priceLabel, sourceName } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Sheet } from './Sheet';

// Asking every provider takes seconds, so the last list shows meanwhile.
const LAST = 'breeze.models.';
const lastList = (agent = ''): ModelOption[] | undefined => {
  try {
    return JSON.parse(localStorage.getItem(LAST + agent) || 'null') ?? undefined;
  } catch {
    return undefined;
  }
};
const keepList = (agent = '', list: ModelOption[]) => {
  try {
    localStorage.setItem(LAST + agent, JSON.stringify(list));
  } catch {
    // Without room for it, the list only takes longer to show.
  }
};

// One sheet serves the chat's model and one-off retries.
export function ModelSheet({
  open,
  onClose,
  title,
  current,
  agent,
  effort,
  onEffort,
  onPick,
  onReset,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  current?: ModelChoice;
  agent?: string;
  /** How hard the current model thinks, or nothing while it decides. */
  effort?: string;
  onEffort?: (level: string) => void;
  onPick: (m: ModelChoice) => void;
  onReset?: () => void;
}) {
  const w = useWorkspace();
  const [query, setQuery] = useState('');
  const [options, setOptions] = useState<ModelOption[]>();
  const [problem, setProblem] = useState('');
  const saved = w.state?.settings.favorite_models ?? [];
  const [favorites, setFavorites] = useState(saved);
  const hidden = w.state?.settings.hidden_providers ?? [];

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setFavorites(saved);
    // Favorites are edited here and saved as they change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  useEffect(() => {
    if (!open) return;
    let active = true;
    setOptions(lastList(agent));
    setProblem('');
    w.client
      .models(agent)
      .then((r) => {
        if (!active) return;
        setOptions(r.models ?? []);
        setProblem(r.problem ?? '');
        if (!r.problem) keepList(agent, r.models ?? []);
      })
      .catch((err) => active && setProblem(errorMessage(err, 'Could not load models')));
    return () => {
      active = false;
    };
  }, [open, w.client, agent, hidden.join()]);

  const star = async (m: ModelOption) => {
    const key = modelKey(m);
    const next = favorites.includes(key) ? favorites.filter((k) => k !== key) : [...favorites, key];
    setFavorites(next);
    try {
      await w.client.updateSettings({ favorite_models: next });
      w.refresh();
    } catch (err) {
      setFavorites(favorites);
      setProblem(errorMessage(err, 'Could not save favorites'));
    }
  };
  const hide = (provider: string, on: boolean) =>
    void w.client.hideModels(provider, on).then(w.refresh, (err) => setProblem(errorMessage(err, 'Could not change this')));
  // A list for one agent was asked for by name.
  const shown = agent ? options : options?.filter((o) => !hidden.includes(o.provider));
  const groups = modelGroups(shown ?? [], favorites, query);
  const paid = options?.some((o) => o.provider === 'openrouter');
  const efforts = (onEffort && current && options?.find((o) => modelKey(o) === modelKey(current))?.efforts) || [];
  return (
    <Sheet open={open} title={title} onClose={onClose}>
      {!!efforts.length && (
        <div role="group" aria-label="Effort" className="mb-3 flex flex-wrap items-center gap-1">
          <span className="mr-1 text-xs font-medium text-dim">Effort</span>
          {efforts.map((level) => (
            <button
              key={level}
              type="button"
              aria-pressed={level === (effort || 'auto')}
              className={'min-h-9 rounded-lg px-2.5 text-sm ' + (level === (effort || 'auto') ? 'bg-primary/10 font-medium text-ink' : 'text-dim hover:bg-hover hover:text-ink')}
              onClick={() => {
                onClose();
                onEffort!(level);
              }}
            >
              {level}
            </button>
          ))}
        </div>
      )}
      <label className="flex items-center gap-2 rounded-xl border border-edge bg-well px-3 focus-within:border-primary/50">
        <Search size={15} className="shrink-0 text-faint" />
        <input
          type="search"
          aria-label="Search models"
          placeholder={paid ? 'Search all models' : 'Search models'}
          className="min-w-0 flex-1 bg-transparent py-2.5 text-base outline-none placeholder:text-faint sm:text-sm"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      </label>
      <div className="-mx-1 mt-3 min-h-0 flex-1 space-y-4 overflow-y-auto px-1 pb-2">
        {!options && !problem && <p className="py-4 text-dim">Loading models…</p>}
        {options && !groups.length && <p className="py-4 text-dim">{query ? 'No matching models.' : options.length || hidden.length ? 'Every model is hidden.' : 'No models set up yet.'}</p>}
        {groups.map((g) => (
          <section key={g.title} aria-label={g.title}>
            <div className="mb-1 flex items-center justify-between gap-2">
              <h3 className="text-xs font-medium text-dim">{g.title}</h3>
              {g.provider && !agent && (
                <button
                  type="button"
                  aria-label={'Hide ' + g.title}
                  className="min-h-8 rounded-lg px-2 text-xs text-faint hover:bg-hover hover:text-ink"
                  onClick={() => hide(g.provider!, true)}
                >
                  Hide
                </button>
              )}
            </div>
            {g.items.map((m) => {
              const key = modelKey(m);
              const active = !!current && modelKey(current) === key;
              const starred = favorites.includes(key);
              return (
                <div key={key} className={'flex items-center rounded-xl ' + (active ? 'bg-primary/10' : 'hover:bg-hover')}>
                  <button
                    type="button"
                    aria-current={active ? 'true' : undefined}
                    className="flex min-h-12 min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left"
                    onClick={() => {
                      onClose();
                      onPick({ provider: m.provider, model: m.model });
                    }}
                  >
                    <span className="min-w-0 flex-1">
                      <span className={'block truncate ' + (active ? 'text-ink' : '')}>{m.name}</span>
                      <span className="block truncate text-xs text-dim">{priceLabel(m)}</span>
                    </span>
                    {active && <Check size={16} className="shrink-0 text-accent" />}
                  </button>
                  {!w.state?.device && (
                    <button
                      type="button"
                      aria-pressed={starred}
                      aria-label={(starred ? 'Remove from favorites: ' : 'Add to favorites: ') + m.name}
                      className="shrink-0 rounded-lg p-3 text-faint hover:text-ink"
                      onClick={() => void star(m)}
                    >
                      <Star size={16} className={starred ? 'fill-accent text-accent' : ''} />
                    </button>
                  )}
                </div>
              );
            })}
          </section>
        ))}
        {!agent && !query && hidden.length > 0 && (
          <section aria-label="Hidden">
            <h3 className="mb-1 text-xs font-medium text-dim">Hidden</h3>
            {hidden.map((id) => (
              <div key={id} className="flex min-h-10 items-center justify-between gap-2 pl-3 text-dim">
                {sourceName(id)}
                <button
                  type="button"
                  aria-label={'Show ' + sourceName(id)}
                  className="min-h-8 rounded-lg px-2 text-xs text-faint hover:bg-hover hover:text-ink"
                  onClick={() => hide(id, false)}
                >
                  Show
                </button>
              </div>
            ))}
          </section>
        )}
        {problem && (
          <p role="alert" className="text-accent">
            {problem}
          </p>
        )}
        {options && !agent && !w.state?.device && !query && !paid && !w.state?.settings.has_openrouter_api_key && (
          <button
            type="button"
            className="text-left link"
            onClick={() => {
              onClose();
              w.settings();
            }}
          >
            Add an OpenRouter key in Settings to use Claude, Gemini and others →
          </button>
        )}
      </div>
      {onReset && (
        <button
          type="button"
          className="mt-2 border-t border-line pt-3 pb-1 text-left text-soft hover:text-ink"
          onClick={() => {
            onClose();
            onReset();
          }}
        >
          Use the default from Settings
        </button>
      )}
    </Sheet>
  );
}
