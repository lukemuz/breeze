import { FileCode2, FileText, Folder, FolderOpen, Globe } from 'lucide-react';

export const DirIcon = ({ open, className = '' }: { open?: boolean; className?: string }) =>
  open ? <FolderOpen size={15} className={'shrink-0 text-primary ' + className} /> : <Folder size={15} className={'shrink-0 text-primary ' + className} />;

export const DocIcon = ({ name = '', page }: { name?: string; page?: boolean }) => {
  if (page || /\.html?$/i.test(name)) return <Globe size={14} className="shrink-0 text-faint" />;
  if (/\.(ts|tsx|js|jsx|mjs|go|py|rs|sh|json|yaml|yml|css|toml|sql)$/i.test(name))
    return <FileCode2 size={14} className="shrink-0 text-faint" />;
  return <FileText size={14} className="shrink-0 text-faint" />;
};

export type Status = 'need' | 'work' | 'new';
const says: Record<Status, string> = { need: 'Needs you', work: 'Working', new: 'New' };
export const StatusDot = ({ is }: { is?: Status }) =>
  is ? <i className="status" data-is={is} role="img" aria-label={says[is]} title={says[is]} /> : null;
