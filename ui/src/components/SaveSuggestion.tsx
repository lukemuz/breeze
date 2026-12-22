import { useState } from 'react';
import { Bookmark, Pin } from 'lucide-react';
import type { SaveSuggestion as Offer } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { inputClass } from './Cards';

export function SaveSuggestion({ offer }: { offer: Offer }) {
  const w = useWorkspace();
  const [text, setText] = useState(offer.text);
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const memory = offer.kind === 'memory';
  const Icon = memory ? Pin : Bookmark;
  const resolve = async (save: boolean) => {
    if (!w.state || busy) return;
    setBusy(true);
    try {
      await w.client.resolveSuggestion(w.state.session_id, offer.id, save, text);
      setDone(true);
      if (save) {
        if (!memory) void w.reload();
        w.notify(memory ? 'Added to Profile & Preferences' : 'Saved to shared notes');
      }
    } catch (error) {
      w.notify(errorMessage(error, 'Could not update suggestion'));
    } finally {
      setBusy(false);
      w.refresh();
    }
  };
  if (done) return null;
  return (
    <aside aria-label="Save suggestion" className="mt-4 space-y-2 rounded-xl border border-white/10 bg-white/[.025] p-3 text-sm">
      <div className="flex items-center gap-2 font-medium break-words text-zinc-200">
        <Icon className="size-4 shrink-0 text-amber-300" />
        {memory ? 'Remember this preference?' : (offer.note_id ? 'Add to ' : 'Save note · ') + offer.title}
      </div>
      {editing ? (
        <textarea autoFocus aria-label="Edit suggestion" value={text} disabled={busy} rows={3}
          className={inputClass} onChange={(e) => setText(e.target.value)} />
      ) : <p className="whitespace-pre-wrap break-words text-zinc-300">{text}</p>}
      <div className="flex flex-wrap items-center gap-3 text-xs">
        <span className="mr-auto w-full break-words text-zinc-400 sm:w-auto">{memory ? 'Profile · Included in every chat' : [offer.project, 'Chat and linked goals'].filter(Boolean).join(' · ')}</span>
        <button disabled={busy} onClick={() => void resolve(false)} className="ml-auto text-zinc-400 hover:text-white">Dismiss</button>
        {!editing && <button disabled={busy} onClick={() => setEditing(true)}>Edit</button>}
        <button disabled={busy || !text.trim()} onClick={() => void resolve(true)} className="font-medium text-amber-300">
          {memory ? 'Remember' : offer.note_id ? 'Append' : 'Save note'}
        </button>
      </div>
    </aside>
  );
}
