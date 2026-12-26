import type { ModelChoice, ModelOption, WorkerInfo } from './api';

export const isAgent = (provider?: string) => provider === 'claude' || provider === 'agy';
export const installedAgents = (workers: WorkerInfo[]) => workers.filter((w) => w.installed && w.enabled && isAgent(w.id));
export const agentSetup = (id: string) => ({ provider: id, toggle_worker: { id, chat: true } });
export const agentHint =
  'Runs the installed app for messages you send, including from your phone. It receives chat text, About me, shared documents and linked paths. Project chats use its tools and permissions. It may keep its own history. Its account and usage limits apply.';
export const agentLimits = 'For photos, Breeze tools, notebook edits and scheduled checks, switch to ChatGPT, OpenRouter or a local model.';

export const modelKey = (m: ModelChoice) => m.provider + ':' + m.model;

const UPPER = new Set(['gpt', 'glm', 'ai', 'oss']);

// Readable without the catalog, which may be offline or no longer list a model.
export function modelName(m?: ModelChoice, options: ModelOption[] = []): string {
  if (!m) return '';
  const known = options.find((o) => modelKey(o) === modelKey(m))?.name;
  if (isAgent(m.provider)) {
    const name = m.provider === 'agy' ? 'Antigravity' : 'Claude Code';
    if (!m.model || m.model === 'default') return name;
    return name + ' · ' + (known || m.model);
  }
  if (known) return known.replace(/^[^:]{1,30}: /, '');
  if (m.provider === 'local') return m.model || 'Local model';
  return (
    m.model
      .split('/')
      .pop()!
      .split(/[-_]/)
      .map((w) => (UPPER.has(w) ? w.toUpperCase() : w.charAt(0).toUpperCase() + w.slice(1)))
      .join(' ') || 'Choose a model'
  );
}

export const providerName = (id: string) =>
  ({ claude: 'Installed agent', agy: 'Installed agent', chatgpt: 'ChatGPT plan', local: 'On your computer', openrouter: 'OpenRouter' })[
    id
  ] ?? id;

export function priceLabel(m: ModelOption): string {
  if (isAgent(m.provider)) return m.model === 'default' ? 'CLI default · Text and shared documents' : modelName(m);
  if (m.provider === 'chatgpt') return 'Included in your plan';
  if (m.provider === 'local') return 'Free';
  if (!m.input_price && !m.output_price) return m.model.endsWith(':free') ? 'Free' : '';
  const usd = (n = 0) => '$' + (n >= 1 ? Number(n.toFixed(2)) : Number(n.toPrecision(2)));
  return `${usd(m.input_price)} in · ${usd(m.output_price)} out per 1M tokens`;
}

export interface ModelGroup {
  title: string;
  items: ModelOption[];
}

const LABS = ['anthropic', 'google', 'openai'];

// Without a search, show a short list: favorites, what's already paid for,
// and the newest from the big labs. Typing searches everything.
export function modelGroups(options: ModelOption[], favorites: string[], query: string): ModelGroup[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length) {
    const items = options.filter((o) => {
      const text = [o.name, o.model, providerName(o.provider), o.provider === 'agy' ? 'Antigravity Gemini' : o.provider === 'claude' ? 'Claude Code' : ''].join(' ').toLowerCase();
      return words.every((w) => text.includes(w));
    });
    return items.length ? [{ title: 'Results', items: items.slice(0, 60) }] : [];
  }
  const starred = favorites.flatMap((key) => options.filter((o) => modelKey(o) === key));
  const rest = options.filter((o) => !favorites.includes(modelKey(o)));
  const recent = LABS.flatMap((lab) =>
    rest
      .filter((o) => o.provider === 'openrouter' && o.model.startsWith(lab + '/') && !o.model.includes(':'))
      .sort((a, b) => (b.created ?? 0) - (a.created ?? 0))
      .slice(0, 4),
  );
  return [
    { title: 'Favorites', items: starred },
    { title: 'Your ChatGPT plan', items: rest.filter((o) => o.provider === 'chatgpt') },
    { title: 'Installed agents', items: rest.filter((o) => isAgent(o.provider) && o.model === 'default') },
    { title: 'Claude Code', items: rest.filter((o) => o.provider === 'claude' && o.model !== 'default') },
    { title: 'Antigravity', items: rest.filter((o) => o.provider === 'agy' && o.model !== 'default') },
    { title: 'On your computer', items: rest.filter((o) => o.provider === 'local') },
    { title: 'Newest on OpenRouter', items: recent },
  ].filter((g) => g.items.length);
}
