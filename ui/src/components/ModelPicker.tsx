import { useEffect, useRef, useState } from 'react';
import { Check, Search, Star, X } from 'lucide-react';
import type { ModelChoice, ModelOption } from '../lib/api';
import { errorMessage } from '../lib/format';
import { modelGroups, modelKey, priceLabel } from '../lib/models';
import { useWorkspace } from '../lib/workspace';

// One dialog serves the chat's model and one-off retries. On a phone it is a
// sheet at the bottom of the screen.
export function ModelPicker({
  title,
  current,
  onPick,
  onReset,
  children,
  className,
  disabled,
  label,
}: {
  title: string;
  current?: ModelChoice;
  onPick: (m: ModelChoice) => void;
  onReset?: () => void;
  children: React.ReactNode;
  className?: string;
  disabled?: boolean;
  label: string;
}) {
  const w = useWorkspace();
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [options, setOptions] = useState<ModelOption[]>();
  const [problem, setProblem] = useState('');
  const saved = w.state?.settings.favorite_models ?? [];
  const [favorites, setFavorites] = useState(saved);

  useEffect(() => {
    if (!open) return;
    let active = true;
    setQuery('');
    setProblem('');
    setFavorites(saved);
    w.client
      .models()
      .then((r) => {
        if (!active) return;
        setOptions(r.models);
        setProblem(r.problem ?? '');
      })
      .catch((err) => active && setProblem(errorMessage(err, 'Could not load models')));
    return () => {
      active = false;
    };
    // Favorites are edited here and saved as they change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, w.client]);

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
  const close = () => dialog.current?.close();
  const groups = modelGroups(options ?? [], favorites, query);
  const paid = options?.some((o) => o.provider === 'openrouter');
  return (
    <>
      <button
        type="button"
        className={className}
        disabled={disabled}
        aria-label={label}
        title={label}
        onClick={() => {
          setOpen(true);
          dialog.current?.showModal();
        }}
      >
        {children}
      </button>
      <dialog
        ref={dialog}
        aria-label={title}
        onClose={() => setOpen(false)}
        onClick={(e) => e.target === e.currentTarget && close()}
        className="mx-auto mt-auto mb-0 w-full max-w-full rounded-t-2xl border border-zinc-700 bg-[#14161b] text-left text-sm font-normal text-zinc-100 backdrop:bg-black/70 sm:mb-auto sm:w-[34rem] sm:rounded-2xl"
      >
        {open && (
          <div className="flex max-h-[80dvh] flex-col p-4 pb-safe">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-base font-semibold">{title}</h2>
              <button type="button" aria-label="Close" className="rounded-lg p-2 hover:bg-white/5" onClick={close}>
                <X size={18} />
              </button>
            </div>
            <label className="flex items-center gap-2 rounded-xl border border-zinc-700 bg-black/20 px-3 focus-within:border-amber-500/50">
              <Search size={15} className="shrink-0 text-zinc-500" />
              <input
                type="search"
                aria-label="Search models"
                placeholder={paid ? 'Search all models' : 'Search models'}
                className="min-w-0 flex-1 bg-transparent py-2.5 text-base outline-none placeholder:text-zinc-500 sm:text-sm"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            <div className="-mx-1 mt-3 min-h-0 flex-1 space-y-4 overflow-y-auto px-1 pb-2">
              {!options && !problem && <p className="py-4 text-zinc-400">Loading models…</p>}
              {problem && (
                <p role="alert" className="text-amber-200">
                  {problem}
                </p>
              )}
              {options && !groups.length && <p className="py-4 text-zinc-400">{query ? 'No matching models.' : 'No models set up yet.'}</p>}
              {groups.map((g) => (
                <section key={g.title} aria-label={g.title}>
                  <h3 className="mb-1 text-xs font-medium text-zinc-400">{g.title}</h3>
                  {g.items.map((m) => {
                    const key = modelKey(m);
                    const active = !!current && modelKey(current) === key;
                    const starred = favorites.includes(key);
                    return (
                      <div key={key} className={'flex items-center rounded-xl ' + (active ? 'bg-amber-400/10' : 'hover:bg-white/5')}>
                        <button
                          type="button"
                          aria-current={active ? 'true' : undefined}
                          className="flex min-h-12 min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left"
                          onClick={() => {
                            close();
                            onPick({ provider: m.provider, model: m.model });
                          }}
                        >
                          <span className="min-w-0 flex-1">
                            <span className={'block truncate ' + (active ? 'text-amber-200' : '')}>{m.name}</span>
                            <span className="block truncate text-xs text-zinc-400">{priceLabel(m)}</span>
                          </span>
                          {active && <Check size={16} className="shrink-0 text-amber-300" />}
                        </button>
                        <button
                          type="button"
                          aria-pressed={starred}
                          aria-label={(starred ? 'Remove from favorites: ' : 'Add to favorites: ') + m.name}
                          className="shrink-0 rounded-lg p-3 text-zinc-500 hover:text-amber-300"
                          onClick={() => void star(m)}
                        >
                          <Star size={16} className={starred ? 'fill-amber-300 text-amber-300' : ''} />
                        </button>
                      </div>
                    );
                  })}
                </section>
              ))}
              {options && !query && !paid && !w.state?.settings.has_openrouter_api_key && (
                <button
                  type="button"
                  className="text-left text-amber-300"
                  onClick={() => {
                    close();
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
                className="mt-2 border-t border-white/10 pt-3 pb-1 text-left text-zinc-300 hover:text-amber-200"
                onClick={() => {
                  close();
                  onReset();
                }}
              >
                Use the default from Settings
              </button>
            )}
          </div>
        )}
      </dialog>
    </>
  );
}
