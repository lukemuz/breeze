import { isDiff } from '../lib/chat';

/** Text from a file or a command, with the lines of a diff in color. */
export function Diff({ text, className = '' }: { text: string; className?: string }) {
  const colored = isDiff(text);
  return (
    <pre className={'overflow-auto rounded-xl bg-well py-2 font-mono text-xs leading-5 text-soft ' + className}>
      {/* The longest line sets the width, so a color reaches the edge while scrolling. */}
      <code className="block w-max min-w-full">
        {text.replace(/\n$/, '').split('\n').map((line, i) => (
          <span
            key={i}
            className={
              'block px-3 ' +
              (!colored
                ? ''
                : line.startsWith('+')
                  ? 'bg-good/12 text-good'
                  : line.startsWith('-')
                    ? 'bg-danger/12 text-danger'
                    : line.startsWith('@@')
                      ? 'text-faint'
                      : '')
            }
          >
            {line || ' '}
          </span>
        ))}
      </code>
    </pre>
  );
}
