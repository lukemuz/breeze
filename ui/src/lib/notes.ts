import type { ChatThread, Note, NoteAccess } from './api';

export type Sharing = 'always' | 'general' | 'private' | 'local';

export const sharingOptions: { id: Sharing; label: string; hint: string }[] = [
  { id: 'general', label: 'When it helps', hint: 'Chats can find, read and add to this note.' },
  { id: 'always', label: 'In every chat', hint: 'Every chat in its folder starts with this note. In the Library, that means every chat.' },
  { id: 'private', label: 'Only when I attach it', hint: 'No chat can see this note until you attach it.' },
];

// Older versions could also keep a note from being attached.
export const neverShared = { id: 'local', label: 'Never', hint: 'No chat can read this note, even if you attach it.' } as const;

/** Older notes may say "selected", which chats treat like private ones. */
export function sharing(access?: NoteAccess): Sharing {
  return access === 'selected' || !access ? 'private' : access;
}

/** Any chat may look this note up without being given it. */
export function inChat(note: Pick<Note, 'access'>) {
  return note.access === 'general' || note.access === 'always';
}

/** About me, then the latest of the other notes. The server lists the latest first. */
export function topNotes(notes: Note[], about: string | undefined, count: number, where?: string): Note[] {
  const others = notes.filter((n) => n.id !== about && (where === undefined || n.project === where));
  return [...notes.filter((n) => n.id === about), ...others.slice(0, count)];
}

/** Leaves out background tasks. The chat that started one links to it. */
export function ownChats(threads: ChatThread[], active: string): ChatThread[] {
  return threads.filter((t) => !t.parent || t.id === active || t.asking || !threads.some((p) => p.id === t.parent));
}

export function chatTitle(t?: ChatThread) {
  return !t || t.empty || !t.title ? 'New chat' : t.title;
}
