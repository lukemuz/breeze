import { useEffect, useRef, useState } from 'react';
import { Archive, X } from 'lucide-react';
import type { ChatArchive, ChatMessage } from '../lib/api';
import { errorMessage, relativeTime } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { Markdown } from './Markdown';

export function ChatArchives({ className, onRestored, onDelete }: {
  className?: string;
  onRestored: (thread: string) => void;
  onDelete: (id: string, head: string, title: string) => Promise<boolean>;
}) {
  const w = useWorkspace();
  const { client } = w;
  const dialog = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState<ChatArchive>();
  const [archives, setArchives] = useState<ChatArchive[]>([]);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [problem, setProblem] = useState('');
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    if (!open) return;
    let active = true;
    setLoading(true);
    setProblem('');
    const timer = setTimeout(
      async () => {
        try {
          if (selected) {
            const rows = await client.archiveMessages(selected.id);
            if (active) setMessages(rows.filter((m) => m.role !== 'activity'));
          } else {
            const list = await client.archives(query);
            if (active) setArchives(list);
          }
        } catch (err) {
          if (active) setProblem(errorMessage(err, 'Cannot read archived chats'));
        } finally {
          if (active) setLoading(false);
        }
      },
      selected ? 0 : 150,
    );
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [open, selected, query, client]);
  const restore = async (a: ChatArchive) => {
    setSaving(true);
    try {
      const { thread } = await client.restoreArchive(a.id);
      dialog.current?.close();
      w.refresh();
      onRestored(thread.id);
    } catch (err) {
      setProblem(errorMessage(err, 'Could not restore this chat'));
    } finally {
      setSaving(false);
    }
  };
  const name = (a: ChatArchive) => a.title || a.preview || 'Chat';
  return (
    <>
      <button
        type="button"
        className={className}
        onClick={() => {
          setSelected(undefined);
          setQuery('');
          setOpen(true);
          dialog.current?.showModal();
        }}
      >
        <Archive size={16} className="text-faint" /> Archived chats
      </button>
      <dialog
        ref={dialog}
        aria-label="Archived chats"
        onClose={() => setOpen(false)}
        className="m-auto w-[min(94vw,42rem)] rounded-2xl border border-edge bg-surface p-5 text-sm text-ink backdrop:bg-scrim"
      >
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 className="truncate text-base font-semibold">{selected ? name(selected) : 'Archived chats'}</h2>
          <button type="button" aria-label="Close archived chats" onClick={() => dialog.current?.close()}>
            <X size={18} />
          </button>
        </div>
        {!selected && (
          <input
            type="search"
            aria-label="Search archived chats"
            className={inputClass}
            placeholder="Search archived chats"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        )}
        <div className="my-4 max-h-[55dvh] space-y-1 overflow-auto">
          {problem ? (
            <p role="alert" className="text-danger">
              {problem}
            </p>
          ) : loading ? (
            <p>Loading…</p>
          ) : selected ? (
            messages.map((m) => (
              <div key={m.id} className="py-2 break-words">
                <p className="text-xs font-medium text-faint">{m.role === 'user' ? 'You' : 'Breeze'}</p>
                {m.role === 'user' ? <p className="whitespace-pre-wrap">{m.body}</p> : <Markdown content={m.body} />}
              </div>
            ))
          ) : archives.length ? (
            archives.map((a) => (
              <div key={a.id} className="flex items-center gap-2 rounded-xl hover:bg-hover">
                <button type="button" className="min-w-0 flex-1 px-3 py-2.5 text-left" onClick={() => setSelected(a)}>
                  <span className="block truncate">{name(a)}</span>
                  <span className="block text-xs text-faint">Archived {relativeTime(a.created_at)}</span>
                </button>
                <button type="button" className="px-3 py-2 text-xs link" disabled={saving} onClick={() => void restore(a)}>
                  Restore
                </button>
              </div>
            ))
          ) : (
            <p className="text-dim">{query ? 'No matches.' : 'Chats you archive appear here.'}</p>
          )}
        </div>
        {selected && (
          <div className="flex justify-between gap-2">
            <button type="button" className={secondaryButton} onClick={() => setSelected(undefined)}>
              Back
            </button>
            <button
              type="button"
              className="ml-auto px-2 text-danger"
              disabled={saving || loading}
              onClick={async () => {
                setSaving(true);
                if (await onDelete(selected.id, selected.head, name(selected))) {
                  setMessages([]);
                  setSelected(undefined);
                }
                setSaving(false);
              }}
            >
              Delete chat
            </button>
            <button type="button" className={primaryButton} disabled={saving || loading} onClick={() => void restore(selected)}>
              Restore chat
            </button>
          </div>
        )}
      </dialog>
    </>
  );
}
