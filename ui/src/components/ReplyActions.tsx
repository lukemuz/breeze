import { useState } from 'react';
import { Check, Copy, RefreshCw, Shuffle } from 'lucide-react';
import type { ChatMessage, MessageVersions, ModelChoice } from '../lib/api';
import { modelName } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { ModelPicker } from './ModelPicker';
import { VersionSwitch } from './VersionSwitch';

const action = 'inline-flex min-h-8 items-center gap-1 rounded-lg hover:text-amber-300 disabled:opacity-40';

export function RetryButtons({ busy, onRetry }: { busy: boolean; onRetry: (m?: ModelChoice) => void }) {
  return (
    <>
      <button type="button" className={action} disabled={busy} onClick={() => onRetry()}>
        <RefreshCw size={13} /> Retry
      </button>
      <ModelPicker title="Retry with another model" label="Retry with another model" className={action} disabled={busy} onPick={onRetry}>
        <Shuffle size={13} /> Retry with…
      </ModelPicker>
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
    <div className="mt-2 flex flex-wrap items-start gap-x-4 text-xs text-zinc-400">
      <span className="-ml-2 empty:hidden">
        <VersionSwitch versions={versions} what="answer" busy={busy} />
      </span>
      {message.model && <span className="inline-flex min-h-8 items-center text-zinc-500">{modelName(message.model)}</span>}
      <button type="button" className={action} onClick={() => void copy()}>
        {copied ? <Check size={13} /> : <Copy size={13} />} {copied ? 'Copied' : 'Copy'}
      </button>
      {latest && <RetryButtons busy={busy} onRetry={onRetry} />}
      {children}
    </div>
  );
}
