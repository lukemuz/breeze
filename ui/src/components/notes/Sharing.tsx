import { Select } from '../Fields';
import { type Sharing as Choice, sharingOptions } from '../../lib/notes';

/** Chooses which chats may read a note. */
export function SharingSelect({
  value,
  onChange,
  disabled,
  hint = true,
}: {
  value: Choice;
  onChange: (next: Choice) => void;
  disabled?: boolean;
  hint?: boolean;
}) {
  // The local-model option only appears on notes that already use it.
  const options = sharingOptions.filter((o) => o.id !== 'local' || value === 'local');
  return (
    <div className="text-xs text-dim">
      <label className="flex flex-wrap items-center gap-x-2 gap-y-1">
        Breeze can use this note
        <Select
          size="small"
          value={value}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value as Choice)}
        >
          {options.map((o) => (
            <option key={o.id} value={o.id}>
              {o.label}
            </option>
          ))}
        </Select>
      </label>
      {hint && <p className="mt-1.5 text-faint">{options.find((o) => o.id === value)?.hint}</p>}
    </div>
  );
}
