import type { ChatThread, Note, NoteAccess } from './api';

export type Sharing = 'always' | 'general' | 'private' | 'local';

export const sharingOptions: { id: Sharing; label: string; hint: string }[] = [
  { id: 'private', label: 'Only when I attach it', hint: 'Breeze sees this note only in chats you attach it to.' },
  { id: 'general', label: 'When it’s relevant', hint: 'Any chat can look this note up and suggest changes to it.' },
  { id: 'always', label: 'In every chat', hint: 'Every chat reads the whole note, whichever model you use. Best for short notes.' },
  { id: 'local', label: 'Only goals on a local model', hint: 'Chats can’t use this note. Goals can, if they run on your local model.' },
];

/** Notes linked to a goal are stored as "selected", which chats treat like private ones. */
export function sharing(access?: NoteAccess): Sharing {
  return access === 'selected' || !access ? 'private' : access;
}

/** Keeps a linked goal's access when the user picks "Only when I attach it". */
export function accessFor(choice: Sharing, linked: boolean): NoteAccess {
  return choice === 'private' && linked ? 'selected' : choice;
}

/** Any chat may look this note up without being given it. */
export function inChat(note: Pick<Note, 'access'>) {
  return note.access === 'general' || note.access === 'always';
}

export interface AboutLine {
  line: number;
  text: string;
  heading: boolean;
}

/** Splits About me into the lines worth showing. `line` indexes the original text. */
export function aboutLines(content: string): AboutLine[] {
  return content
    .split('\n')
    .map((raw, line) => {
      const heading = /^\s*#+\s+/.test(raw);
      return { line, heading, text: raw.replace(heading ? /^\s*#+\s+/ : /^\s*[-*+]\s+/, '').trim() };
    })
    .filter((l) => l.text);
}

/** Changes, removes (no text) or adds (no line) one entry and leaves the rest alone. */
export function editAbout(content: string, line: number | undefined, text: string): string {
  const clean = text.replace(/\s+/g, ' ').trim();
  const lines = content.trimEnd() ? content.trimEnd().split('\n') : [];
  if (line === undefined) {
    if (clean) lines.push('- ' + clean);
  } else if (!clean) lines.splice(line, 1);
  else lines[line] = (/^\s*(?:#+|[-*+])\s+/.exec(lines[line])?.[0] ?? '') + clean;
  return lines.length ? lines.join('\n') + '\n' : '';
}

/** Hides unused chats, except the open one. */
export function visibleChats(threads: ChatThread[], active: string): ChatThread[] {
  return threads.filter((t) => !t.empty || t.id === active);
}

export function chatTitle(t?: ChatThread) {
  return !t || t.empty || !t.title ? 'New chat' : t.title;
}
