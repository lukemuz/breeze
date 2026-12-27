import { ChevronRight } from 'lucide-react';
import { Markdown } from '../components/Markdown';
import { Steps } from '../components/Steps';
import type { ChatMessage } from '../lib/api';

/** What Breeze did on the way to an answer. It is one quiet line until someone wants to know. */
export function Work({ parts }: { parts: (ChatMessage | ChatMessage[])[] }) {
  const steps = parts.reduce((n, p) => n + (Array.isArray(p) ? p.length : 0), 0);
  return (
    <details className="work">
      <summary>
        {steps === 1 ? 'Took 1 step' : `Took ${steps} steps`}
        <ChevronRight size={14} />
      </summary>
      <div>{parts.map((p, i) => (Array.isArray(p) ? <Steps key={i} calls={p} open /> : <Markdown key={p.id} content={p.body} />))}</div>
    </details>
  );
}
