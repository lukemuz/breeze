import type { Task } from '../lib/api';
import { memo, useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Check, Copy } from 'lucide-react';
import { dayLabel, splitDates } from '../lib/format';

interface MarkdownNode {
  type: string;
  value?: string;
  children?: MarkdownNode[];
  data?: { hName: string; hProperties: Record<string, string> };
}

/** Shows a task's @2026-12-26 as "Sat, Dec 26". */
function readableDates() {
  const visit = (node: MarkdownNode) => {
    node.children = node.children?.flatMap((child) => {
      if (child.type !== 'text' || !child.value?.includes('@')) {
        visit(child);
        return [child];
      }
      return splitDates(child.value).map(({ text, day }) =>
        day
          ? {
              type: 'emphasis',
              data: { hName: 'time', hProperties: { dateTime: day } },
              children: [{ type: 'text', value: dayLabel(day) }],
            }
          : { type: 'text', value: text },
      );
    });
  };
  return visit;
}

function CodeBlock({ children, className }: { children?: React.ReactNode; className?: string }) {
  const [copied, setCopied] = useState(false);
  const text = String(children ?? '').replace(/\n$/, '');
  const lang = className?.replace(/^language-/, '') ?? '';

  const copy = () => {
    navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };

  return (
    <div className="my-3 overflow-hidden rounded-xl border border-line bg-well">
      <div className="flex items-center justify-between border-b border-line px-3 py-1.5 text-xs text-dim">
        <span className="font-mono uppercase tracking-wider">{lang || 'code'}</span>
        <button
          type="button"
          onClick={copy}
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-dim transition hover:bg-hover hover:text-ink"
        >
          {copied ? <Check className="h-3 w-3 text-good" /> : <Copy className="h-3 w-3" />}
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <pre className="overflow-x-auto p-3.5 text-[13px] leading-relaxed text-ink">
        <code className="font-mono">{text}</code>
      </pre>
    </div>
  );
}

function MarkdownBody({ content, tasks, onToggle }: { content: string; tasks?: Task[]; onToggle?: (task: Task) => void }) {
  const byLine = new Map(tasks?.map((t) => [t.line, t]));
  return (
    <div className="breeze-md space-y-2.5 text-[15px] leading-7 text-ink">
      <ReactMarkdown
        remarkPlugins={[remarkGfm, readableDates]}
        components={{
          img: ({ alt }) => <span>{alt || 'Image omitted'}</span>,
          h1: ({ children }) => <h1 className="mt-4 text-xl font-semibold tracking-tight text-strong">{children}</h1>,
          h2: ({ children }) => <h2 className="mt-4 text-lg font-semibold tracking-tight text-ink">{children}</h2>,
          h3: ({ children }) => <h3 className="mt-3 text-base font-semibold text-ink">{children}</h3>,
          time: ({ dateTime, children }) => (
            <time dateTime={dateTime} className="ml-0.5 text-[13px] whitespace-nowrap text-dim">
              {children}
            </time>
          ),
          p: ({ children }) => <p className="leading-7 text-ink">{children}</p>,
          ul: ({ children }) => <ul className="list-disc space-y-1 pl-5 text-ink">{children}</ul>,
          ol: ({ children }) => <ol className="list-decimal space-y-1 pl-5 text-ink">{children}</ol>,
          li: ({ children, node, className }) => {
            const task = byLine.get((node?.position?.start.line ?? 0) - 1);
            if (!task || !onToggle || !className?.includes('task-list-item')) return <li className="leading-7">{children}</li>;
            return (
              <li className="task-row relative ml-1 list-none leading-7 [&>input:disabled]:hidden [&>p>input:disabled]:hidden">
                <input
                  aria-label={task.text}
                  className="absolute top-[0.3rem] -left-6"
                  type="checkbox"
                  checked={task.done}
                  onChange={() => onToggle(task)}
                />
                {children}
              </li>
            );
          },
          strong: ({ children }) => <strong className="font-semibold text-strong">{children}</strong>,
          a: ({ href, children }) => (
            <a
              href={href}
              target={href?.startsWith('#conversation=') ? '_self' : '_blank'}
              rel="noreferrer"
              className="link"
            >
              {children}
            </a>
          ),
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-primary/50 pl-3.5 italic text-dim">{children}</blockquote>
          ),
          table: ({ children }) => (
            <div className="my-3 overflow-x-auto rounded-xl border border-line">
              <table className="w-full border-collapse text-left text-sm">{children}</table>
            </div>
          ),
          thead: ({ children }) => <thead className="bg-control text-xs uppercase tracking-wider text-dim">{children}</thead>,
          th: ({ children }) => <th className="border-b border-line px-3 py-2 font-medium">{children}</th>,
          td: ({ children }) => <td className="border-b border-line px-3 py-2 text-soft">{children}</td>,
          code: ({ className, children, ...props }) => {
            const isBlock = Boolean(className) || String(children ?? '').includes('\n');
            if (isBlock) {
              return <CodeBlock className={className}>{children}</CodeBlock>;
            }
            return (
              <code {...props} className="rounded-md bg-active px-1.5 py-0.5 font-mono text-[13px] text-ink">
                {children}
              </code>
            );
          },
          pre: ({ children }) => <>{children}</>,
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  );
}

export const Markdown = memo(MarkdownBody);
