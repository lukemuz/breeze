import { ChevronDown, Folder, FolderOpen, FolderPlus } from 'lucide-react';
import { useWorkspace } from '../lib/workspace';
import { FolderIcon } from './FolderIcon';
import { Menu } from './Menu';

/** The folder a chat is in. Choosing another one moves the chat there, before its first message or after. */
export function FolderPick({ folder, disabled, move, add }: {
  folder: string;
  disabled: boolean;
  move: (folder: string) => void;
  /** Adds a folder, and then moves the chat into it. */
  add: (kind: 'link' | 'new') => void;
}) {
  const w = useWorkspace();
  const now = w.folders.find((f) => f.name === folder);
  const name = now ? w.folderTitle(folder) : 'No folder';
  const icon = (color?: string) => () => <FolderIcon size={16} color={color} />;
  return (
    <Menu
      label={'Change folder. Now in ' + name}
      title="The folder this chat is in"
      className="flex min-h-9 min-w-0 items-center gap-1.5 rounded-lg px-2 text-xs text-soft hover:bg-hover hover:text-ink disabled:opacity-60"
      disabled={disabled}
      items={[
        ...w.folders
          .filter((f) => !f.closed || f.name === folder)
          .map((f) => ({
            label: w.folderTitle(f.name),
            note: f.path,
            icon: icon(f.color),
            checked: f.name === folder,
            onSelect: () => move(f.name),
          }))
          .sort((a, b) => a.label.localeCompare(b.label)),
        { label: 'No folder', icon: Folder, checked: !now, onSelect: () => move('') },
        !w.state?.device && { label: 'Another folder on this computer…', icon: FolderOpen, divided: true, onSelect: () => add('link') },
        { label: 'New folder…', icon: FolderPlus, divided: !!w.state?.device, onSelect: () => add('new') },
      ]}
    >
      {now ? <FolderIcon size={16} color={now.color} /> : <Folder size={15} className="shrink-0 text-faint" />}
      <span className="truncate">{name}</span>
      <ChevronDown size={13} className="shrink-0 text-faint" />
    </Menu>
  );
}
