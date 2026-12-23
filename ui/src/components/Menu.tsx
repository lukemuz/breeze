import { type ReactNode, useId, useRef } from 'react';
import type { LucideIcon } from 'lucide-react';

export interface MenuItem {
  label: string;
  icon?: LucideIcon;
  onSelect?: () => void;
  /** Downloads a file instead of running onSelect. */
  download?: { name: string; href: string };
  danger?: boolean;
  disabled?: boolean;
}

/** A button that opens a short list of actions above everything else. */
export function Menu({
  label,
  items,
  className,
  disabled,
  children,
}: {
  label: string;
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
    'flex min-h-11 w-full items-center gap-2.5 rounded-lg px-3 text-left text-sm hover:bg-white/5 disabled:opacity-40 sm:min-h-9 ';
  return (
    <>
      <button
        ref={button}
        type="button"
        className={className}
        disabled={disabled}
        aria-label={label}
        aria-haspopup="menu"
        title={label}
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
        className="fixed inset-auto m-0 min-w-48 rounded-xl border border-zinc-700 bg-[#191b21] p-1 text-zinc-200 shadow-2xl shadow-black/60"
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
          e.currentTarget.querySelector<HTMLElement>('[role=menuitem]')?.focus({ preventScroll: true });
        }}
      >
        {items.map((item) => {
          if (!item) return null;
          const { label, icon: Icon, download, danger, disabled, onSelect } = item;
          const content = (
            <>
              {Icon && <Icon size={15} className="shrink-0 opacity-70" />}
              {label}
            </>
          );
          const look = row + (danger ? 'text-rose-300' : '');
          return download ? (
            <a key={label} role="menuitem" className={look} download={download.name} href={download.href} onClick={close}>
              {content}
            </a>
          ) : (
            <button
              key={label}
              type="button"
              role="menuitem"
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
