import { useEffect, useState } from 'react';
import { Sparkles } from 'lucide-react';
import type { JobItem, WorkerInfo } from '../../lib/api';
import { JobCard, SectionTitle, cardClass, inputClass, primaryButton } from '../Cards';

export function WorkerDispatch({
  workers,
  jobs,
  workspaceRoot,
  onRun,
  onCancel,
}: {
  workers: WorkerInfo[];
  jobs: JobItem[];
  workspaceRoot: string;
  onRun: (worker: string, prompt: string, workDir: string) => Promise<boolean>;
  onCancel: (id: string) => void;
}) {
  const usable = workers.filter((w) => w.installed && w.enabled);
  const [worker, setWorker] = useState(usable[0]?.id ?? '');
  const [prompt, setPrompt] = useState('');
  const [workDir, setWorkDir] = useState('');
  useEffect(() => {
    if (!usable.some((w) => w.id === worker) && usable[0]) setWorker(usable[0].id);
  }, [usable, worker]);
  return (
    <div className="space-y-4">
      <div className={`${cardClass} p-5`}>
        <h2 className="text-base font-semibold text-zinc-100">Hand off to a coding CLI</h2>
        <p className="mt-0.5 text-xs text-zinc-400">
          Runs a one-off job with a CLI you already pay for. Folders must be inside{' '}
          <code className="font-mono text-zinc-300">{workspaceRoot || '(set a workspace in Settings)'}</code>.
        </p>
        {usable.length === 0 ? (
          <p className="mt-3 text-xs text-zinc-500">No CLI workers are installed and enabled. Turn one on in Settings.</p>
        ) : (
          <>
            <div className="mt-4 flex flex-wrap gap-2">
              {usable.map((w) => (
                <button
                  key={w.id}
                  type="button"
                  onClick={() => setWorker(w.id)}
                  className={`rounded-xl border px-3 py-1.5 text-xs font-medium transition ${
                    worker === w.id ? 'border-amber-500/60 bg-amber-500/15 text-amber-200' : 'border-zinc-800 bg-zinc-900/70 text-zinc-300'
                  }`}
                >
                  {w.name} <span className="font-mono text-[10px] text-zinc-500">{w.mode}</span>
                </button>
              ))}
            </div>
            <textarea
              rows={2}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="What should it do?"
              className={`${inputClass} mt-3`}
            />
            <div className="mt-3 flex gap-2">
              <input
                value={workDir}
                onChange={(e) => setWorkDir(e.target.value)}
                placeholder="Folder inside the workspace (optional)"
                className={`${inputClass} font-mono text-xs`}
              />
              <button
                type="button"
                disabled={!prompt.trim() || !worker}
                onClick={async () => {
                  if (await onRun(worker, prompt.trim(), workDir.trim())) setPrompt('');
                }}
                className={primaryButton}
              >
                <Sparkles className="h-3.5 w-3.5" />
                Start
              </button>
            </div>
          </>
        )}
      </div>
      <SectionTitle>Recent jobs ({jobs.length})</SectionTitle>
      {jobs.length === 0 && <p className="text-xs text-zinc-500">No jobs yet.</p>}
      {jobs.map((j) => (
        <JobCard key={j.id} job={j} onCancel={onCancel} />
      ))}
    </div>
  );
}
