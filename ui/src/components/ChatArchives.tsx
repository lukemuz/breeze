import { useEffect, useRef, useState } from 'react';
import { History, X } from 'lucide-react';
import type { ChatArchive, ChatMessage } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { inputClass, primaryButton, secondaryButton } from './Cards';

export function ChatArchives({ session, busy, resume }: { session: string; busy: boolean; resume: (id: string) => Promise<boolean> }) {
  const { client } = useWorkspace();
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
            const rows = await client.archiveMessages(session, selected.id);
            if (active) setMessages(rows);
          } else {
            const list = await client.archives(session, query);
            if (active) setArchives(list);
          }
        } catch (err) {
          if (active) setProblem(errorMessage(err, 'Cannot read conversation history'));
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
  }, [open, selected, query, client, session]);
  return (
    <>
      <button
        className="ml-auto flex items-center gap-1 hover:text-amber-300"
        onClick={() => {
          setSelected(undefined);
          setQuery('');
          setOpen(true);
          dialog.current?.showModal();
        }}
      >
        <History size={14} /> History
      </button>
      <dialog
        ref={dialog}
        onClose={() => setOpen(false)}
        className="m-auto w-[min(92vw,40rem)] rounded-2xl border border-zinc-700 bg-[#14161b] p-5 text-sm text-zinc-100 backdrop:bg-black/70"
      >
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-base font-semibold">
            {selected ? new Date(selected.created_at).toLocaleString() : 'Archived conversations'}
          </h2>
          <button aria-label="Close history" onClick={() => dialog.current?.close()}>
            <X size={18} />
          </button>
        </div>
        {!selected && (
          <input
            type="search"
            className={inputClass}
            placeholder="Search this chat’s history"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        )}
        <div className="my-4 max-h-[50vh] space-y-3 overflow-auto">
          {loading ? (
            <p>Loading…</p>
          ) : problem ? (
            <p role="alert">{problem}</p>
          ) : selected ? (
            messages.map((m) => (
              <div key={m.id} className="whitespace-pre-wrap break-words">
                <p className="text-xs font-semibold capitalize text-zinc-400">{m.role}</p>
                {m.body}
              </div>
            ))
          ) : archives.length ? (
            archives.map((a) => (
              <button key={a.id} className="block w-full rounded-xl p-3 text-left hover:bg-zinc-800" onClick={() => setSelected(a)}>
                <span className="block text-xs text-zinc-400">
                  {new Date(a.created_at).toLocaleString()}
                  {a.legacy && ' · Older archive'}
                </span>
                {a.preview || 'Conversation'}
              </button>
            ))
          ) : (
            <p className="text-zinc-400">{query ? 'No matches.' : 'No archived conversations in this chat.'}</p>
          )}
        </div>
        {selected && (
          <>
            <p className="mb-3 text-xs text-zinc-400">
              {selected.legacy && 'This archive has no recorded source. Check it before resuming in Main Chat. '}
              Resuming archives the current conversation. Your next message can share this history with the current model.
            </p>
            <div className="flex justify-between gap-2">
              <button className={secondaryButton} onClick={() => setSelected(undefined)}>
                Back
              </button>
              <button
                className={primaryButton}
                disabled={busy || saving || loading || !!problem}
                onClick={async () => {
                  setSaving(true);
                  if (await resume(selected.id)) dialog.current?.close();
                  setSaving(false);
                }}
              >
                Resume conversation
              </button>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}
