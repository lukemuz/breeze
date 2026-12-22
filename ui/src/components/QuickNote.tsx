import { useEffect, useRef, useState } from 'react';
import { NotebookPen, X } from 'lucide-react';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { inputClass, primaryButton } from './Cards';

export function QuickNote() {
  const w = useWorkspace();
  const dialog = useRef<HTMLDialogElement>(null);
  const editor = useRef<HTMLTextAreaElement>(null);
  const [body, setBody] = useState('');
  const [title, setTitle] = useState('');
  const [project, setProject] = useState('');
  const [shared, setShared] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const open = () => {
    dialog.current?.showModal();
    editor.current?.focus();
  };
  useEffect(() => {
    const shortcut = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'y') {
        e.preventDefault();
        if (!e.repeat) open();
      }
    };
    window.addEventListener('keydown', shortcut);
    return () => window.removeEventListener('keydown', shortcut);
  }, []);
  const clear = () => {
    setBody(''); setTitle(''); setProject(''); setShared(false); setProblem('');
    dialog.current?.close();
  };
  const save = async () => {
    if (busy || !body.trim()) return;
    setBusy(true);
    setProblem('');
    const firstLine = body.trim().split(/[\r\n]/)[0].replace(/^#+\s*/, '');
    try {
      await w.client.saveNote({
        title: title.trim() || Array.from(firstLine).slice(0, 60).join('') || 'Quick note',
        body, project: project.trim(), access: shared ? 'general' : 'private',
      });
      clear();
      void w.reload();
      w.notify(shared ? 'Note saved for Chat' : 'Private note saved');
    } catch (err) {
      setProblem(errorMessage(err, 'Could not save note'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <button
        type="button" aria-label="Quick note" title="Quick note (Ctrl or ⌘ + Shift + Y)"
        aria-keyshortcuts="Control+Shift+Y Meta+Shift+Y"
        className="shrink-0 rounded-lg p-2 text-zinc-400 hover:bg-white/5 hover:text-amber-300" onClick={open}
      >
        <NotebookPen size={17} />
      </button>
      <dialog ref={dialog} aria-label="Capture a note" onCancel={(e) => { if (busy) e.preventDefault(); }}
        className="m-auto w-[min(94vw,34rem)] rounded-2xl border border-zinc-700 bg-[#14161b] p-5 text-sm text-zinc-100 shadow-xl backdrop:bg-black/70">
        <form onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <fieldset disabled={busy} className="min-w-0 space-y-4">
            <div className="flex items-center gap-2">
              <NotebookPen size={17} className="text-amber-300" />
              <h2 className="flex-1 text-base font-semibold">Quick note</h2>
              <button type="button" aria-label="Close and keep draft" onClick={() => dialog.current?.close()}><X size={18} /></button>
            </div>
            <input className="w-full text-base font-medium outline-none placeholder:text-zinc-500" placeholder="Title (optional)" aria-label="Note title"
              value={title} onChange={(e) => setTitle(e.target.value)} maxLength={240} />
            <textarea ref={editor} className="block max-h-[40dvh] w-full resize-y text-[15px] leading-6 outline-none placeholder:text-zinc-500"
              aria-label="Quick note text" placeholder="Write something down…" rows={6} value={body} onChange={(e) => setBody(e.target.value)}
              onKeyDown={(e) => { if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') { e.preventDefault(); void save(); } }} />
            <input className={inputClass} placeholder="Project (optional)" list="quick-projects" aria-label="Note project"
              value={project} onChange={(e) => setProject(e.target.value)} maxLength={120} />
            <datalist id="quick-projects">
              {[...new Set(w.notes.map((n) => n.project).filter(Boolean))].map((p) => <option key={p} value={p} />)}
            </datalist>
            {problem && <p role="alert" className="text-rose-300">{problem}</p>}
            <div className="flex flex-wrap items-center gap-3 border-t border-white/10 pt-4">
              <label className="mr-auto flex w-full items-center gap-2 text-xs text-zinc-300 sm:w-auto">
                <input type="checkbox" className="accent-amber-400" checked={shared} onChange={(e) => setShared(e.target.checked)} />
                Share with Chat and linked goals
              </label>
              <button type="button" className="ml-auto text-xs text-zinc-400" onClick={clear}>Discard</button>
              <button className={primaryButton} disabled={!body.trim()} title="Ctrl or ⌘ + Enter">{shared ? 'Save for Chat' : 'Save private note'}</button>
            </div>
          </fieldset>
        </form>
      </dialog>
    </>
  );
}
