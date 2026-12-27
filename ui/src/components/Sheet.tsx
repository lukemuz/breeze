import { type ReactNode, useEffect, useRef } from 'react';
import { X } from 'lucide-react';

/** A dialog that sits at the bottom of a phone screen and in the middle of a larger one. Its content only exists while it is open. */
export function Sheet({
  open, title, wide = false, onClose, children,
}: {
  open: boolean;
  title: string;
  wide?: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    if (open) dialog.current?.showModal();
    else dialog.current?.close();
  }, [open]);
  return (
    <dialog
      ref={dialog}
      aria-label={title}
      onClose={(e) => e.target === e.currentTarget && onClose()}
      onClick={(e) => e.target === e.currentTarget && onClose()}
      className={
        'mx-auto mt-auto mb-0 w-full max-w-full rounded-t-2xl border border-edge bg-raised text-left text-sm font-normal text-ink backdrop:bg-scrim sm:mb-auto sm:rounded-2xl ' +
        (wide ? 'sm:w-[56rem]' : 'sm:w-[34rem]')
      }
    >
      {open && (
        <div className="flex max-h-[80dvh] flex-col p-4 pb-safe">
          <div className="mb-2 flex shrink-0 items-center justify-between">
            <h2 className="text-base font-semibold">{title}</h2>
            <button type="button" aria-label="Close" className="-mr-1 rounded-lg p-2 text-dim hover:bg-hover" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
          {children}
        </div>
      )}
    </dialog>
  );
}
