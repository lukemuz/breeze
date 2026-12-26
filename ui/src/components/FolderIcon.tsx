import { Check } from 'lucide-react';

const colors = ['Honey', 'Peach', 'Rose', 'Lilac', 'Sky', 'Mint'];

// Use a named palette so the same folder is recognizable in both themes.
export function FolderIcon({ color, size = 19, open }: { color?: string; size?: number; open?: boolean }) {
  return (
    <svg className="folder-icon shrink-0" data-color={color} width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      <path
        d="M2 6.5A2.5 2.5 0 0 1 4.5 4h4c1.6 0 2.5 2.6 4.1 2.6h6.8A2.6 2.6 0 0 1 22 9.2v8.2a2.6 2.6 0 0 1-2.6 2.6H4.6A2.6 2.6 0 0 1 2 17.4Z"
        fill="currentColor"
      />
      <path d="M5 9.4h14v7H5z" fill="#fff" opacity=".9" />
      <path
        d="M2 12a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5.4a2.6 2.6 0 0 1-2.6 2.6H4.6A2.6 2.6 0 0 1 2 17.4Z"
        fill="color-mix(in srgb, currentColor 78%, white)"
        transform={open ? 'matrix(1 0 -.16 1 3 0)' : undefined}
      />
    </svg>
  );
}

export function FolderColors({ color, choose }: { color: string; choose: (c: string) => void }) {
  return (
    <fieldset>
      <legend className="mb-1 text-xs text-dim">Folder color</legend>
      <div className="flex flex-wrap gap-1">
        {colors.map((name) => (
          <button
            className="relative grid size-10 place-items-center rounded-xl aria-pressed:bg-active hover:bg-hover"
            key={name}
            type="button"
            aria-label={name}
            title={name}
            aria-pressed={name === color}
            onClick={() => choose(name)}
          >
            <FolderIcon color={name} size={28} />
            {name === color && <Check size={13} strokeWidth={3} className="absolute top-[16px] text-on-primary" />}
          </button>
        ))}
      </div>
    </fieldset>
  );
}
