import { createPortal } from 'react-dom';

/** The name of what is open and its actions, portaled into the top header when full-screen. */
export const Bar = ({ into, title, children }: { into: HTMLElement | null; title: string; children: React.ReactNode }) =>
  into &&
  createPortal(
    <div className="flex min-w-0 flex-1 items-center gap-1.5">
      <h2 className="min-w-0 flex-1 truncate text-sm font-medium text-strong">{title}</h2>
      {children}
    </div>,
    into,
  );
