import { useState } from 'react';
import { Check, Copy, RefreshCw, Shuffle } from 'lucide-react';
import type { ChatMessage, MessageVersions, ModelChoice } from '../lib/api';
import { modelName } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Menu } from './Menu';
import { ModelSheet } from './ModelPicker';
import { VersionSwitch } from './VersionSwitch';

/** A quiet icon, large enough for a thumb. */
export const iconAction =
  'grid size-10 place-items-center rounded-lg text-faint hover:bg-hover hover:text-ink disabled:opacity-40 sm:size-8';

/** Asks again, with the same model or another one. */
export function RetryMenu({ busy, onRetry }: { busy: boolean; onRetry: (m?: ModelChoice) => void }) {
  const [models, setModels] = useState(false);
  return (
    <>
      <Menu
        label="Retry"
        className={iconAction}
        disabled={busy}
        items={[
          { label: 'Retry', icon: RefreshCw, onSelect: () => onRetry() },
          { label: 'Retry with another model…', icon: Shuffle, onSelect: () => setModels(true) },
        ]}
      >
        <RefreshCw size={15} />
      </Menu>
      <ModelSheet open={models} onClose={() => setModels(false)} title="Retry with another model" onPick={onRetry} />
    </>
  );
}

export function ReplyActions({
  message,
  versions,
  latest,
  busy,
  onRetry,
  children,
}: {
  message: ChatMessage;
  versions?: MessageVersions;
  latest: boolean;
  busy: boolean;
  onRetry: (m?: ModelChoice) => void;
  children: React.ReactNode;
}) {
  const w = useWorkspace();
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(message.body);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Browsers only allow this on HTTPS or localhost.
      w.notify('Copying needs HTTPS or this computer. Select the text instead.');
    }
  };
  return (
    <div className="reply-actions -ml-2.5 mt-1 flex flex-wrap items-center text-xs text-faint sm:-ml-2">
      <button type="button" className={iconAction} aria-label="Copy reply" title="Copy" onClick={() => void copy()}>
        {copied ? <Check size={15} className="text-good" /> : <Copy size={15} />}
      </button>
      {latest && <RetryMenu busy={busy} onRetry={onRetry} />}
      {children}
      <VersionSwitch versions={versions} what="answer" busy={busy} />
      {message.model && <span className="ml-1.5 truncate">{modelName(message.model)}</span>}
    </div>
  );
}
