import { type ComponentProps, useLayoutEffect, useRef, useState } from 'react';
import { CalendarDays, ChevronDown } from 'lucide-react';
import { dayLabel } from '../lib/format';

// Both fields draw their own face and lay the browser's control over it,
// invisible. That keeps the native picker, and iOS doesn't zoom in on them.
const face =
  'relative inline-flex items-center gap-1.5 rounded-xl border bg-control text-ink has-[:hover:enabled]:bg-hover has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-primary has-[:disabled]:opacity-50 ';
const sizes = { field: 'w-full border-line px-3 py-2 text-sm', small: 'border-edge px-2.5 py-1.5 text-xs font-medium' };
const cover = 'absolute inset-0 size-full cursor-pointer appearance-none opacity-0';

export function Select({ size = 'field', className = '', ...props }: Omit<ComponentProps<'select'>, 'size'> & { size?: 'field' | 'small' }) {
  const select = useRef<HTMLSelectElement>(null);
  const [shown, setShown] = useState('');
  // The options are only known once they are in the page.
  useLayoutEffect(() => setShown(select.current?.selectedOptions[0]?.label ?? ''));
  return (
    <span className={face + sizes[size] + ' ' + className}>
      <span aria-hidden="true" className="min-w-0 flex-1 truncate text-left">
        {shown}
      </span>
      <ChevronDown aria-hidden="true" size={14} className="shrink-0 text-faint" />
      <select ref={select} className={cover} {...props} />
    </span>
  );
}

export function DateField({
  value,
  onChange,
  placeholder = 'Choose a date',
  className = '',
  ...props
}: Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'type'> & { value: string; onChange: (day: string) => void }) {
  return (
    <span className={face + 'border-line px-3 py-2 text-sm whitespace-nowrap ' + className}>
      <CalendarDays aria-hidden="true" size={15} className="shrink-0 text-dim" />
      {(value || placeholder) && (
        <span aria-hidden="true" className={value ? '' : 'text-faint'}>
          {value ? dayLabel(value) : placeholder}
        </span>
      )}
      <input
        type="date"
        className={cover}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onClick={(e) => {
          try {
            e.currentTarget.showPicker();
          } catch {
            // The browser opens it by itself.
          }
        }}
        {...props}
      />
    </span>
  );
}
