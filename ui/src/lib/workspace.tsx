import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import type { BreezeClient, BreezeState, GoalCreate, Note, Task } from './api';
import { errorMessage } from './format';

export function dayKey(d = new Date()) {
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
}

export function useNotebook(client: BreezeClient, notify: (text: string) => void) {
  const [allNotes, setNotes] = useState<Note[]>([]);
  const [problem, setProblem] = useState('');
  const seq = useRef(0);
  const reload = useCallback(async () => {
    const id = ++seq.current;
    try {
      const list = await client.notes();
      if (id === seq.current) {
        setNotes(list);
        setProblem('');
      }
    } catch (err) {
      if (id === seq.current) setProblem(errorMessage(err, 'Cannot read notes'));
    }
  }, [client]);
  useEffect(() => {
    setNotes([]);
    void reload();
    window.addEventListener('focus', reload);
    const timer = setInterval(() => {
      if (!document.hidden) void reload();
    }, 60000);
    return () => {
      seq.current++;
      window.removeEventListener('focus', reload);
      clearInterval(timer);
    };
  }, [reload]);
  const update = async (request: Promise<Note>) => {
    try {
      const note = await request;
      await reload();
      return note;
    } catch (err) {
      notify(errorMessage(err, 'Unable to save'));
      await reload();
      return null;
    }
  };
  const save = ({ tasks, updated, ...note }: Partial<Note>) => update(client.saveNote(note));
  const toggle = (note: Note, t: Task) => update(client.toggleTask(note, t.line, !t.done));
  const notes = allNotes.filter((n) => !n.archived);
  const archived = allNotes.filter((n) => n.archived);
  const daily = notes.find((n) => n.title === dayKey() && n.project === 'Daily');
  return { notes, archived, problem, reload, save, toggle, daily, client, notify };
}

export interface Workspace extends ReturnType<typeof useNotebook> {
  state: BreezeState | null;
  openArtifact: (slug: string) => void;
  decision: (text: string) => void;
  openNote: (id: string) => void;
  openGoal: (id: string) => void;
  newGoal: (seed: GoalCreate) => void;
  settings: () => void;
  discuss: (note: Note) => void;
  showVersion: (message: string) => void;
  refresh: () => void;
}
export const WorkspaceContext = createContext<Workspace | null>(null);
export function useWorkspace() {
  const w = useContext(WorkspaceContext);
  if (!w) throw new Error('Missing Breeze workspace');
  return w;
}
