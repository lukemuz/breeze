import type { Task } from '../lib/api';
import { useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Check, Copy } from 'lucide-react';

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
    <div className="my-3 overflow-hidden rounded-xl border border-zinc-800/90 bg-[#0b0c0f]">
      <div className="flex items-center justify-between border-b border-zinc-800/80 px-3 py-1.5 text-[11px] text-zinc-400">
        <span className="font-mono uppercase tracking-wider">{lang || 'code'}</span>
        <button
          type="button"
          onClick={copy}
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-zinc-400 transition hover:bg-zinc-800 hover:text-zinc-100"
        >
          {copied ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <pre className="overflow-x-auto p-3.5 text-[13px] leading-relaxed text-zinc-200">
        <code className="font-mono">{text}</code>
      </pre>
    </div>
  );
}

export function Markdown({ content, tasks, onToggle }: { content: string; tasks?: Task[]; onToggle?: (task: Task) => void }) {
  const byLine = new Map(tasks?.map((t) => [t.line, t]));
  return (
    <div className="breeze-md space-y-2.5 text-[15px] leading-7 text-zinc-200">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          img: ({ alt }) => <span>{alt || 'Image omitted'}</span>,
          h1: ({ children }) => <h1 className="mt-4 text-xl font-semibold tracking-tight text-zinc-50">{children}</h1>,
          h2: ({ children }) => <h2 className="mt-4 text-lg font-semibold tracking-tight text-zinc-100">{children}</h2>,
          h3: ({ children }) => <h3 className="mt-3 text-base font-semibold text-zinc-100">{children}</h3>,
          p: ({ children }) => <p className="leading-7 text-zinc-200">{children}</p>,
          ul: ({ children }) => <ul className="list-disc space-y-1 pl-5 text-zinc-200">{children}</ul>,
          ol: ({ children }) => <ol className="list-decimal space-y-1 pl-5 text-zinc-200">{children}</ol>,
          li: ({ children, node, className }) => {
            const task = byLine.get((node?.position?.start.line ?? 0) - 1);
            if (!task || !onToggle || !className?.includes('task-list-item')) return <li className="leading-7">{children}</li>;
            return (
              <li className="relative list-none leading-7 [&>input:disabled]:hidden [&>p>input:disabled]:hidden">
                <input
                  aria-label={task.text}
                  className="absolute top-1.5 -left-5 size-4 cursor-pointer"
                  type="checkbox"
                  checked={task.done}
                  onChange={() => onToggle(task)}
                />
                {children}
              </li>
            );
          },
          strong: ({ children }) => <strong className="font-semibold text-zinc-50">{children}</strong>,
          a: ({ href, children }) => (
            <a
              href={href}
              target={href?.startsWith('#conversation=') ? '_self' : '_blank'}
              rel="noreferrer"
              className="text-amber-400 underline decoration-amber-400/40 underline-offset-2 hover:text-amber-300"
            >
              {children}
            </a>
          ),
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-amber-500/50 pl-3.5 italic text-zinc-400">{children}</blockquote>
          ),
          table: ({ children }) => (
            <div className="my-3 overflow-x-auto rounded-xl border border-zinc-800">
              <table className="w-full border-collapse text-left text-sm">{children}</table>
            </div>
          ),
          thead: ({ children }) => <thead className="bg-zinc-900/90 text-xs uppercase tracking-wider text-zinc-400">{children}</thead>,
          th: ({ children }) => <th className="border-b border-zinc-800 px-3 py-2 font-medium">{children}</th>,
          td: ({ children }) => <td className="border-b border-zinc-800/60 px-3 py-2 text-zinc-300">{children}</td>,
          code: ({ className, children, ...props }) => {
            const isBlock = Boolean(className) || String(children ?? '').includes('\n');
            if (isBlock) {
              return <CodeBlock className={className}>{children}</CodeBlock>;
            }
            return (
              <code {...props} className="rounded-md bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[13px] text-amber-200">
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
