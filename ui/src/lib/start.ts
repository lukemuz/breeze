import type { ArtifactMeta, ChatThread, Note, Project } from './api';
import { relativeTime } from './format.ts';
import { chatTitle, inChat } from './notes.ts';

const WORDS = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten'];

/** Says what is waiting, as in “Two things need you, and one is new.” */
export function waiting({ needs, due, fresh }: { needs: number; due: number; fresh: number }): string {
  const parts = [
    { n: needs, one: 'needs you', many: 'need you' },
    { n: due, one: 'is due', many: 'are due' },
    { n: fresh, one: 'is new', many: 'are new' },
  ].filter((p) => p.n > 0);
  if (!parts.length) return 'You’re all caught up. What’s next?';
  const said = parts.map(({ n, one, many }, i) => {
    const count = WORDS[n] ?? String(n);
    return i ? `${count.toLowerCase()} ${n === 1 ? one : many}` : `${count} ${n === 1 ? 'thing ' + one : 'things ' + many}`;
  });
  return said.length === 1 ? said[0] + '.' : `${said.slice(0, -1).join(', ')}, and ${said.at(-1)}.`;
}

export interface Start {
  title: string;
  why: string;
  chat?: string;
  /** Text to begin a message with. */
  draft?: string;
  folder?: string;
}

/** One line of a note without its Markdown signs. */
export const plain = (text: string) =>
  text
    .replace(/\*\*|__|`/g, '')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/\s+/g, ' ')
    .trim();

/** A long task in a few words, without its Markdown. The message keeps all of it. */
export function brief(text: string, most = 60): string {
  const all = plain(text);
  if (all.length <= most) return all;
  const cut = all.slice(0, most);
  const word = cut.lastIndexOf(' ');
  return cut.slice(0, word > most / 2 ? word : most).replace(/[\s,;:.(]+$/, '') + '…';
}

/** Up to three places to begin that come from the user's own things, so that an empty line is never the only choice. */
export function startingPoints({
  threads,
  notes,
  folders,
  artifacts,
  about,
  folder = '',
}: {
  threads: ChatThread[];
  notes: Note[];
  folders: Project[];
  artifacts: ArtifactMeta[];
  about?: string;
  folder?: string;
}): Start[] {
  const out: Start[] = [];
  const here = <T>(list: T[], where: (item: T) => string | undefined) => (folder ? list.filter((x) => (where(x) || '') === folder) : list);
  const last = here(threads, (t) => t.folder).find((t) => !t.empty && !t.parent && !t.unread && !t.asking && !t.busy);
  if (last) out.push({ title: `Carry on with “${chatTitle(last)}”`, why: `You talked about it ${ago(last.updated_at)}`, chat: last.id });
  const open = here(notes, (n) => n.project)
    .filter(inChat)
    .flatMap((n) =>
      n.tasks
        .filter((t) => !t.done && t.text)
        .slice(0, 1)
        .map((t) => ({ n, t })),
    )[0];
  if (open)
    out.push({
      title: `Get started on “${brief(open.t.text)}”`,
      why: `It’s on your list in ${open.n.title}`,
      draft: `Help me get started on “${open.t.text}” from ${open.n.title}.`,
      folder: open.n.project || undefined,
    });
  const linked = folder ? undefined : folders.find((f) => f.linked && !f.closed && !f.parent);
  if (linked)
    out.push({
      title: `See where ${linked.title} stands`,
      why: `In ${linked.path ?? linked.title}`,
      draft: 'What changed here recently, and what is left to do?',
      folder: linked.name,
    });
  if (folder && out.length < 3)
    out.push({
      title: 'Catch up on this folder',
      why: 'I’ll read what’s here and point to the files',
      draft: 'What’s in this folder, and what changed recently?',
      folder,
    });
  if (!about && !folder)
    out.push({
      title: 'Tell me what to know about you',
      why: 'I’ll keep it in a file you can read and change',
      draft: 'Here’s what to know about me: ',
    });
  if (!folder && !artifacts.some((a) => a.chat))
    out.push({
      title: 'Make a page you can come back to',
      why: 'Like a budget, a tracker or a trip plan. It’s saved as a file',
      draft: 'Make me a page for ',
    });
  if (!folder)
    out.push({
      title: 'Plan the rest of today',
      why: 'Tell me what’s on your mind, in any order',
      draft: 'Help me plan the rest of today. I have to ',
    });
  return out.slice(0, 3);
}

function ago(at?: string) {
  const text = relativeTime(at);
  return text === 'just now' || !text ? 'just now' : text;
}

/** Something the open chat uses, and where it is on the computer. */
export interface Source {
  /** Which file or folder it is: folder:NAME, note:ID, page:SLUG or file:FOLDER/PATH. */
  is: string;
  name: string;
  path: string;
  /** A file in a linked folder. */
  within?: { folder: string; path: string };
  /** Read in every chat, so it goes without saying. */
  always?: boolean;
  /** A whole folder, not one file in it. */
  folder?: boolean;
  open?: () => void;
  /** Stops using it. Some things are read in every chat. */
  drop?: () => void;
}

/** Says what is in use, as in “Using Plan.md in ~/Documents/Breeze”. home is where notes and pages are. */
export function usingLine(sources: Source[], home = ''): string {
  const now = sources.filter((s) => !s.always);
  const files = new Map<string, string[]>();
  for (const s of now) if (!s.folder) files.set(s.path, [...(files.get(s.path) ?? []), s.name]);
  const said = [...files].map(([path, [first, ...rest]]) => {
    const names = rest.length > 1 ? `${first} and ${rest.length} more files` : rest.length ? `${first} and ${rest[0]}` : first;
    return `${names} in ${path}`;
  });
  // A folder goes without saying once a file in it is named.
  for (const { folder, path } of now) if (folder && ![...files.keys()].some((f) => (f + '/').startsWith(path + '/'))) said.push(path);
  if (!said.length) return home ? 'Using ' + home : 'Using only what you type';
  return 'Using ' + (said.length > 1 ? said.slice(0, -1).join(', ') + ', and ' + said.at(-1) : said[0]);
}

/** A sentence or two reads best in large type. */
export function isShort(text: string): boolean {
  const t = text.trim();
  return t.length > 0 && t.length <= 120 && !/\n|```|^\s*([-*#>|]|\d+\.)\s|https?:|!\[/.test(t);
}
