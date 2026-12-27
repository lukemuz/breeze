import { type ComponentType, type ReactNode, useId, useRef } from 'react';
import { Check } from 'lucide-react';

interface MenuItem {
  label: string;
  icon?: ComponentType<{ size?: number; className?: string }>;
  /** A second line. */
  note?: string;
  /** For a choice between items: whether this one holds now. */
  checked?: boolean;
  /** Starts another group. */
  divided?: boolean;
  onSelect?: () => void;
  /** Downloads a file instead of running onSelect. */
  download?: { name: string; href: string };
  danger?: boolean;
  disabled?: boolean;
}

/** A button that opens a short list of actions above everything else. */
export function Menu({
  label,
  title = label,
  items,
  className,
  disabled,
  children,
}: {
  label: string;
  title?: string;
  items: (MenuItem | false | undefined)[];
  className?: string;
  disabled?: boolean;
  children: ReactNode;
}) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const close = () => panel.current?.hidePopover();
  const row =
    'flex min-h-11 w-full items-center gap-2.5 rounded-lg px-3 text-left text-sm hover:bg-hover disabled:opacity-40 sm:min-h-9 ';
  return (
    <>
      <button
        ref={button}
        type="button"
        className={className}
        disabled={disabled}
        aria-label={label}
        aria-haspopup="menu"
        title={title}
        popoverTarget={id}
      >
        {children}
      </button>
      <div
        ref={panel}
        id={id}
        popover="auto"
        role="menu"
        aria-label={label}
        className="fixed inset-auto m-0 max-h-[min(70dvh,32rem)] max-w-[calc(100vw-1rem)] min-w-48 overflow-y-auto rounded-xl border border-edge bg-raised p-1 text-ink shadow-2xl shadow-shade"
        // Hidden until it has a size to position with.
        onBeforeToggle={(e) => {
          if (e.newState === 'open') e.currentTarget.style.opacity = '0';
        }}
        onToggle={(e) => {
          if (e.newState !== 'open') return;
          const from = button.current!.getBoundingClientRect();
          const own = e.currentTarget.getBoundingClientRect();
          const below = from.bottom + 4 + own.height <= window.innerHeight - 8;
          e.currentTarget.style.top = Math.max(8, below ? from.bottom + 4 : from.top - own.height - 4) + 'px';
          e.currentTarget.style.left = Math.max(8, Math.min(from.left, window.innerWidth - own.width - 8)) + 'px';
          e.currentTarget.style.opacity = '1';
          e.currentTarget.querySelector<HTMLElement>('[aria-checked=true], [role=menuitem]')?.focus({ preventScroll: true });
        }}
      >
        {items.map((item) => {
          if (!item) return null;
          const { label, note, icon: Icon, download, danger, disabled, checked, divided, onSelect } = item;
          const content = (
            <>
              {Icon && <Icon size={15} className="shrink-0 opacity-70" />}
              {note || checked !== undefined ? (
                <>
                  <span className="min-w-0 flex-1 truncate py-1">
                    {label}
                    {note && <span className="block truncate text-xs text-dim">{note}</span>}
                  </span>
                  {checked && <Check size={15} className="shrink-0 text-accent" />}
                </>
              ) : (
                label
              )}
            </>
          );
          const look = row + (danger ? 'text-danger ' : '') + (divided ? 'mt-1 border-t border-line' : '');
          return download ? (
            <a key={label} role="menuitem" className={look} download={download.name} href={download.href} onClick={close}>
              {content}
            </a>
          ) : (
            <button
              key={label}
              type="button"
              role={checked === undefined ? 'menuitem' : 'menuitemradio'}
              aria-checked={checked}
              className={look}
              disabled={disabled}
              onClick={() => {
                close();
                onSelect?.();
              }}
            >
              {content}
            </button>
          );
        })}
      </div>
    </>
  );
}
