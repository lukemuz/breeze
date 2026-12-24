import { useEffect, useRef } from 'react';
import { ArrowLeft, X } from 'lucide-react';
import type { ArtifactMeta } from '../lib/api';
import { useWide } from '../lib/screen';
import { ArtifactPane, paneIcon } from './ArtifactPane';

/** An open artifact: beside the chat, or over the whole screen of a phone. */
export function ArtifactPanel({
  onClose,
  ...props
}: {
  artifact: ArtifactMeta;
  rev: number;
  onRefresh: () => void;
  onChanged: () => void;
  onClose: () => void;
}) {
  const wide = useWide();
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (wide) return;
    const from = document.activeElement;
    back.current?.focus();
    return () => {
      // The chat behind it accepts focus again only once this is gone.
      requestAnimationFrame(() => from instanceof HTMLElement && from.focus({ preventScroll: true }));
    };
  }, [wide]);
  return (
    <aside
      role={wide ? undefined : 'dialog'}
      aria-modal={wide ? undefined : true}
      aria-label={`Artifact: ${props.artifact.title}`}
      className="fixed inset-0 z-40 flex min-w-0 flex-col bg-page pt-safe lg:static lg:z-auto lg:w-1/2 lg:shrink-0 lg:border-l lg:border-line lg:pt-0"
    >
      <ArtifactPane
        key={props.artifact.slug}
        {...props}
        before={
          !wide && (
            <button ref={back} type="button" aria-label="Back to the chat" title="Back to the chat" className={paneIcon} onClick={onClose}>
              <ArrowLeft size={18} />
            </button>
          )
        }
        after={
          wide && (
            <button type="button" aria-label="Close artifact" title="Close" className={paneIcon} onClick={onClose}>
              <X size={18} />
            </button>
          )
        }
      />
    </aside>
  );
}
