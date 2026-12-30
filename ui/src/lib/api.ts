export interface ChatAttachment {
  name: string;
  media_type: string;
  image_block?: number;
}

export interface AttachmentInput {
  name: string;
  media_type: string;
  data: string;
}

/** What is on screen when a message is sent. */
export interface Work {
  diff?: boolean;
  folder: string;
  note?: string;
  file?: string;
  revision?: string;
  destination: ModelChoice;
}
export interface Preview {
  diff?: string;
  entries?: { name: string; dir: boolean }[];
  text?: string;
  revision?: string;
  tasks?: Task[];
}
export interface ChatThread {
  head: string;
  /** Where it is kept. */
  folder?: string;
  /** The linked folder it picked up to work in, if that is not its own. */
  place?: string;
  id: string;
  title: string;
  preview?: string;
  updated_at?: string;
  busy?: boolean;
  empty?: boolean;
  /** Breeze wrote here since the user last looked. */
  unread?: boolean;
  /** Something here waits for approval. */
  asking?: boolean;
  /** The chat that started this one as a background task. */
  parent?: string;
  running?: boolean;
  /** This task works in a separate copy of the project. */
  copy?: boolean;
  follow?: ChatFollow;
}

/** What differs from the last commit, or from the start of a separate copy. */
export interface ProjectChanges {
  git: boolean;
  branch?: string;
  copy?: boolean;
  files: FileChange[];
  more?: number;
}
export interface FileChange {
  path: string;
  status: 'changed' | 'new' | 'deleted';
  added: number;
  removed: number;
  diff?: string;
  private?: boolean;
}

/** What Breeze keeps doing in a chat on its own. */
export interface ChatFollow {
  model?: ModelChoice;
  what: string;
  since: string;
  /** Missing while paused or waiting for the user. */
  next?: string;
  checking?: boolean;
  failing?: boolean;
  paused?: boolean;
  /** Newest first. Only on the open chat. */
  log?: { at: string; note?: string; trouble?: string; told?: boolean }[];
}

export type FollowAction = 'check' | 'pause' | 'resume' | 'stop' | 'read';

export interface MemoryChange {
  id: string;
  at: string;
  added?: string;
  removed?: string;
  undone?: boolean;
}

export interface NoteRef {
  id: string;
  title: string;
}

/** Something about the user that Breeze read elsewhere and may remember. */
export interface SaveSuggestion {
  id: string;
  text: string;
}

export interface ConversationHit {
  title: string;
  link: string;
  role: string;
  snippet: string;
  before?: string;
  after?: string;
  date?: string;
  approximate?: boolean;
  archived: boolean;
}

export interface ConversationView {
  title: string;
  thread?: string;
  match: string;
  messages: ChatMessage[];
}

export interface ModelChoice {
  provider: string;
  model: string;
}

export interface ModelOption extends ModelChoice {
  name: string;
  context?: number;
  input_price?: number;
  output_price?: number;
  images: boolean;
  created?: number;
  /** How hard it can think, lowest first. "auto" leaves it to the agent. */
  efforts?: string[];
}

/** One of an installed agent's own slash commands. */
export interface AgentCommand {
  name: string;
  /** What can follow the name. */
  hint?: string;
  about: string;
}

export interface PushDevice {
  id: string;
  name: string;
  added: string;
}

export interface PhoneSetup {
  sessions?: PushDevice[];
  setup: 'install' | 'signin' | 'serve' | 'ready';
  address: string;
  port: string;
  signed_in: boolean;
  push_key: string;
  devices: PushDevice[];
}

export interface MessageVersions {
  ids: string[];
  current: number;
}

export interface SavedChange {
  id: string;
  kind: 'note' | 'artifact' | 'file' | 'checkpoint';
  action: string;
  target: string;
  title: string;
  undone?: boolean;
}

export interface ChatMessage {
  sources?: Record<string, string>;
  model?: ModelChoice;
  /** Wordings of this user message, and the answers it received. */
  versions?: MessageVersions;
  replies?: MessageVersions;
  remembered?: MemoryChange[];
  /** Notes and artifacts this reply changed. */
  saved?: SavedChange[];
  suggestion?: SaveSuggestion;
  id: string;
  role: 'user' | 'assistant' | 'activity' | 'wake' | string;
  body: string;
  attachments?: ChatAttachment[];
  tool_name?: string;
  target?: string;
  tool_error?: boolean;
  /** Another chat wrote this message to start a background task. */
  brief?: boolean;
  /** This step has a diff or output to open. */
  detail?: boolean;
  created_at?: string;
}

export interface ChatArchive {
  head: string;
  id: string;
  title?: string;
  preview: string;
  created_at: string;
}

/** What a yes also covers: this tool, or all work in the folder, for the rest of the chat. */
export type Lasting = 'always' | 'auto';

export interface ApprovalItem {
  editor?: 'prompt' | 'json' | 'note';
  edited?: boolean;
  /** The user may allow this tool for the rest of the chat. */
  can_always?: boolean;
  /** The user may stop the questions about work in this chat's folder. */
  can_auto?: boolean;
  id: string;
  tool: string;
  title: string;
  detail: string;
  session_id?: string;
  status: 'pending' | 'approved' | 'denied' | 'canceled';
  created_at: string;
  resolved_at?: string;
}

export interface InboxItem {
  id: string;
  kind: string;
  title: string;
  body: string;
  created_at: string;
  dismissed: boolean;
}

/** One file or directory, the way a file manager lists it. */
export interface FolderItem {
  name: string;
  dir?: boolean;
  modified: string;
  /** What opens for it, if it is more than a file. */
  note?: string;
  page?: string;
  folder?: string;
}
export interface FolderPlace {
  path: string;
  linked: boolean;
  items: FolderItem[];
  more?: number;
}

export interface Project {
  /** Where it is on the computer, and where its notes and pages are. */
  path?: string;
  notes_path?: string;
  parent?: string;
  subdir?: string;
  closed?: boolean;
  color?: string;
  root?: string;
  pinned?: boolean;
  linked?: boolean;
  /** New chats here start with Approve for me. */
  auto?: boolean;
  id: string;
  name: string;
  title: string;
  version: number;
  apps: string[] | null;
}
export type NoteAccess = 'private' | 'local' | 'selected' | 'general' | 'always';
export type Task = { line: number; text: string; due?: string; done: boolean };
export type Note = {
  /** Its name in the folder. */
  file?: string;
  editor?: string;
  source_chat?: string;
  archived?: boolean;
  id: string;
  title: string;
  access: NoteAccess;
  project: string;
  revision: string;
  body: string;
  updated: string;
  tasks: Task[];
  origin?: string;
};
export interface BriefItem {
  section?: 'agenda' | 'news' | 'needs' | 'health';
  id: string;
  kind: string;
  title: string;
  detail?: string;
  at: string;
  chat?: string;
  note?: string;
  revision?: string;
  line: number;
  due?: string;
  review?: string;
  until?: string;
}
export interface BriefingReport {
  summary?: {
    status: 'off' | 'empty' | 'pending' | 'generating' | 'ready' | 'unavailable' | 'error';
    text?: string;
    generated_at?: string;
  };
  day: string;
  as_of: string;
  items: BriefItem[];
}
export interface ServiceConnection {
  id: string;
  name: string;
  description: string;
  account?: string;
  revision: string;
  oauth?: 'github' | 'google';
  configured?: boolean;
  drafts?: boolean;
  pending?: boolean;
  problem?: string;
}
export interface MCPTool {
  account?: string;
  id: string;
  server: string;
  name: string;
  description: string;
  read_only: boolean;
}
export interface MCPServer {
  remote?: boolean;
  id: string;
  revision: string;
  description: string;
  tools: MCPTool[];
}
export interface ChatGPTState {
  revision: string;
  accounts?: { id: string; label: string }[];
  active?: string;
  models?: { slug: string; display_name: string }[];
  model?: string;
  pending?: boolean;
  background: boolean;
  problem?: string;
}

export interface Agent {
  id: string;
  name: string;
}

/** What one step changed or printed. */
export interface StepDetail {
  diff?: string;
  output?: string;
}

export interface ArtifactMeta {
  /** Its name in the folder. */
  file?: string;
  folder?: string;
  slug: string;
  title: string;
  description: string;
  pinned: boolean;
  refresh_prompt: string;
  updated_at: string;
  /** The chat where Breeze last worked on it. */
  chat?: string;
}

export interface ArtifactVersion {
  id: number;
  at: string;
}

interface ArtifactFull extends ArtifactMeta {
  html: string;
}

export interface PublicSettings {
  ai_briefing: boolean;
  briefing_provider?: '' | 'chatgpt' | 'openrouter' | 'local';
  provider: 'chatgpt' | 'openrouter' | 'local' | string;
  agents: Record<string, { on: boolean; model?: string }>;
  openrouter_model: string;
  favorite_models?: string[];
  /** Providers left out of the model picker. */
  hidden_providers?: string[];
  has_openrouter_api_key: boolean;
  has_local_api_key: boolean;
  local_base_url: string;
  local_model: string;
  companion_name: string;
  notify: {
    app_url: string;
    include_details: boolean;
    quiet_start: string;
    quiet_end: string;
  };
  voice: {
    stt_base_url: string;
    stt_model: string;
    has_stt_api_key: boolean;
    auto_send: boolean;
  };
  search: { mode: '' | 'exa' | 'brave' | 'off'; has_brave_key: boolean };
}

export interface BreezeState {
  desktop_version?: string;
  library_path?: string;
  /** The folder with notes, pages and new folders. */
  files_path?: string;
  can_open_folders?: boolean;
  device?: string;
  desktop?: { session: string; note?: string };
  chatgpt?: ChatGPTState;
  connections?: ServiceConnection[];
  mcp?: MCPServer[];
  connector_error?: string;
  companion_name: string;
  session_id: string;
  threads?: ChatThread[];
  chat_model?: ModelChoice & { default: boolean; effort?: string };
  chat_notes?: NoteRef[];
  chat_follow?: ChatFollow;
  /** Connected tools that may act in this chat without asking. */
  chat_allowed?: string[];
  messages: ChatMessage[];
  chat_busy: boolean;
  live_draft: string;
  live_activity: string;
  live_output?: string;
  /** Sent while Breeze was working and not read yet. */
  waiting?: ChatMessage[];
  approvals: ApprovalItem[];
  pending_count: number;
  inbox: InboxItem[];
  /** Coding agents installed on the computer that runs Breeze. */
  agents: Agent[];
  /** This chat works in its folder without asking. */
  chat_auto: boolean;
  /** The note about the user. Empty while there is none. */
  about_me: string;
  /** Pinned notes and files, as note:ID or file:FOLDER/PATH. Pages have their own mark. */
  pins?: string[];
  artifacts: ArtifactMeta[];
  settings: PublicSettings;
  server_time: string;
}

export interface WireEvent {
  position?: number;
  type:
    | 'connected'
    | 'delivered'
    | 'token'
    | 'tool_start'
    | 'tool_output'
    | 'tool_end'
    | 'approval'
    /** Breeze puts something on screen because the user asked. */
    | 'show'
    | 'artifact_updated'
    | 'notes_changed'
    | 'state_changed'
    | 'turn_done'
    | 'turn_error';
  session_id?: string;
  text?: string;
  tool_name?: string;
  detail?: string;
  seq: number;
  time: string;
}

export const MAIN_SESSION = 'main';

export class BreezeClient {
  baseUrl: string;
  token: string;

  constructor(baseUrl: string, token: string) {
    this.baseUrl = baseUrl.replace(/\/+$/, '');
    this.token = token.trim();
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    const headers: Record<string, string> = { ...(init?.headers as Record<string, string> | undefined) };
    if (this.token) headers['Authorization'] = `Bearer ${this.token}`;
    if (init?.body) headers['Content-Type'] = 'application/json';
    const res = await fetch(`${this.baseUrl}${path}`, {
      signal:
        path.startsWith('/api/state') || path === '/api/chat' || path === '/api/chat/delivery' || path === '/api/chat/model'
          ? AbortSignal.timeout(15000)
          : undefined,
      ...init,
      headers,
    });
    const data = await res.json().catch(() => {
      if (res.ok) throw new Error('Incomplete response');
      return {};
    });
    if (!res.ok) {
      const err = new Error(data?.error || `HTTP ${res.status}`) as Error & { status?: number };
      err.status = res.status;
      throw err;
    }
    return data as T;
  }

  private post<T>(path: string, body: unknown = {}): Promise<T> {
    return this.request<T>(path, { method: 'POST', body: JSON.stringify(body) });
  }

  wsUrl(): string {
    const wsBase = this.baseUrl.replace(/^http(s?):\/\//, (_m, s) => `ws${s}://`);
    return `${wsBase}/api/events?token=${encodeURIComponent(this.token)}`;
  }

  revealFolder(folder: string, linked: boolean) {
    return this.post('/api/desktop/reveal', { folder, linked });
  }
  quit() {
    return this.post('/api/desktop/quit');
  }
  desktopView(session: string, note?: string) {
    return this.post('/api/desktop-view', { session, note });
  }
  getState(session = MAIN_SESSION): Promise<BreezeState> {
    return this.request('/api/state?session=' + encodeURIComponent(session));
  }

  // Image requests use the same bearer header as state. Keep the token out
  // of the DOM, browser history and server request URLs.
  async chatImage(message: string, block: number, thumbnail: boolean, signal: AbortSignal) {
    const path = '/api/chat/images/' + encodeURIComponent(message) + '/' + block;
    const res = await fetch(this.baseUrl + path + (thumbnail ? '?thumbnail=1' : ''), {
      headers: { Authorization: 'Bearer ' + this.token },
      signal,
    });
    if (!res.ok) throw new Error('Image unavailable');
    return res.blob();
  }

  // Chat
  sendChat(
    message: string,
    session = MAIN_SESSION,
    mcp: string[] = [],
    attachments: AttachmentInput[] = [],
    /** The artifact the user has been looking at in this chat. */
    artifact = '',
    request_id?: string,
    work?: Work,
  ): Promise<{ ok: boolean; error?: string }> {
    return this.post('/api/chat', {
      request_id,
      work,
      session_id: session,
      message,
      mcp,
      attachments: attachments.length ? attachments : undefined,
      artifact,
      sync: false,
    });
  }
  retryChat(session: string, mcp: string[], model?: ModelChoice, artifact = '', work?: Work): Promise<{ ok: boolean }> {
    return this.post('/api/chat/retry', { session_id: session, mcp, artifact, work, ...model });
  }
  setChatModel(session: string, model?: ModelChoice): Promise<{ ok: boolean }> {
    return this.post('/api/chat/model', { session_id: session, ...model });
  }
  models(agent?: string): Promise<{ models: ModelOption[]; problem?: string }> {
    return this.request('/api/models' + (agent ? '?' + new URLSearchParams({ agent }) : ''));
  }
  /** Leaves a provider out of the model picker, or brings it back. */
  hideModels(provider: string, hidden: boolean): Promise<{ ok: boolean }> {
    return this.post('/api/models/hide', { provider, hidden });
  }
  /** Sets how hard the chat's model thinks. "auto" leaves it to the model. */
  setChatEffort(session: string, effort: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/effort', { session_id: session, effort });
  }
  /** What the agent in this chat offers. It has no commands unless the chat works in a folder. */
  agentCommands(session: string): Promise<{ commands: AgentCommand[]; efforts: string[] | null }> {
    return this.request('/api/chat/commands?' + new URLSearchParams({ session }));
  }
  /** Sends what was left waiting when a reply stopped. */
  sendWaiting(session: string): Promise<unknown> {
    return this.post('/api/chat/waiting', { session_id: session });
  }
  takeBack(session: string, id: string): Promise<unknown> {
    return this.post('/api/chat/waiting', { session_id: session, take_back: id });
  }
  changes(where: { folder: string } | { session: string }): Promise<ProjectChanges> {
    return this.request('/api/changes?' + new URLSearchParams(where));
  }
  commit(folder: string, message: string, paths: string[]): Promise<{ commit: string }> {
    return this.post('/api/changes/commit', { folder, message, paths });
  }
  /** Settles a task's separate copy. Conflicts mean that nothing happened yet. */
  endCopy(session: string, action: 'bring' | 'combine' | 'discard'): Promise<{ conflicts?: string[] | null }> {
    return this.post('/api/chat/copy', { session_id: session, action });
  }
  cancelChat(session = MAIN_SESSION): Promise<{ ok: boolean; stopped: boolean }> {
    return this.post('/api/chat/cancel', { session_id: session });
  }
  showVersion(session: string, message: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/version', { session_id: session, message_id: message });
  }
  delivery(session: string, id: string): Promise<{ status: 'unsent' | 'accepted' | 'interrupted' | 'complete' }> {
    return this.post('/api/chat/delivery', { session, id });
  }
  directories(path: string): Promise<{ path: string; parent: string; selectable: boolean; entries: { name: string; path: string }[] }> {
    return this.post('/api/directories', { path });
  }
  fileChat(session: string, folder: string): Promise<unknown> {
    return this.post('/api/chat/folder', { session, folder });
  }
  /** Ends a chat's work in a folder it picked up. */
  leaveFolder(session_id: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/leave', { session_id });
  }
  preview(folder: string, path: string, diff = false): Promise<Preview> {
    return this.request('/api/folder/preview?' + new URLSearchParams({ folder, path, diff: String(diff) }));
  }
  saveFolderFile(folder: string, path: string, revision: string, text: string): Promise<Preview> {
    return this.post('/api/folder/file', { folder, path, revision, text });
  }
  toggleFolderTask(folder: string, path: string, revision: string, line: number, done: boolean): Promise<Preview> {
    return this.post('/api/folder/file', { folder, path, revision, line, done });
  }
  /** The real files of a folder. */
  contents(folder: string, path = ''): Promise<{ places: FolderPlace[] }> {
    return this.request('/api/folder/contents?' + new URLSearchParams({ folder, path }));
  }
  /** Shows a folder in the file manager of this computer. */
  openFolder(folder: string, linked: boolean) {
    return this.post('/api/folder/open', { folder, linked });
  }
  folderFiles(folder: string): Promise<{ files: string[] }> {
    return this.request('/api/folder/files?' + new URLSearchParams({ folder }));
  }
  revoke(id: string): Promise<unknown> {
    return this.request('/api/phone/devices/' + encodeURIComponent(id), { method: 'DELETE' });
  }
  createThread(title = '', note_ids: string[] = [], folder = ''): Promise<{ ok: boolean; thread: ChatThread }> {
    return this.post('/api/chat/threads', { title, note_ids, folder });
  }
  renameThread(id: string, title: string): Promise<{ ok: boolean }> {
    return this.request(`/api/chat/threads/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ title }) });
  }
  editChat(session: string, message: string, text: string, mcp: string[], artifact = '', work?: Work): Promise<{ ok: boolean }> {
    return this.post('/api/chat/edit', { session_id: session, message_id: message, text, mcp, artifact, work });
  }
  setChatNotes(session: string, note_ids: string[]): Promise<{ ok: boolean }> {
    return this.post('/api/chat/notes', { session_id: session, note_ids });
  }
  follow(session: string, action: FollowAction): Promise<{ ok: boolean }> {
    return this.post('/api/chat/follow', { session_id: session, action });
  }
  /** Lets a chat work in its folder without asking, or makes it ask again. */
  setAuto(session_id: string, auto: boolean): Promise<{ ok: boolean }> {
    return this.post('/api/chat/access', { session_id, auto });
  }
  stepDetail(session: string, id: string): Promise<StepDetail> {
    return this.request(`/api/chat/activity/${encodeURIComponent(id)}?session=${encodeURIComponent(session)}`);
  }
  undoSave(session: string, id: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/undo', { session_id: session, id });
  }
  /** Ends a permission given for the rest of a chat. */
  askAgain(session: string, id: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/ask-again', { session_id: session, id });
  }
  deleteThread(id: string, head: string): Promise<{ ok: boolean }> {
    return this.request(`/api/chat/threads/${encodeURIComponent(id)}/permanent?${new URLSearchParams({ head })}`, { method: 'DELETE' });
  }
  archiveThread(id: string): Promise<{ ok: boolean }> {
    return this.request(`/api/chat/threads/${encodeURIComponent(id)}`, { method: 'DELETE' });
  }
  async transcribeAudio(blob: Blob, filename = 'recording.webm'): Promise<{ text: string }> {
    const form = new FormData();
    form.append('file', blob, filename);
    const headers: Record<string, string> = {};
    if (this.token) headers['Authorization'] = `Bearer ${this.token}`;
    const res = await fetch(`${this.baseUrl}/api/voice/transcribe`, { method: 'POST', headers, body: form });
    const data = (await res.json().catch(() => ({}))) as { text?: string; error?: string };
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return { text: data.text || '' };
  }

  searchConversations(query: string, from: string, to: string, offset: number, signal: AbortSignal) {
    return this.request<{ hits: ConversationHit[]; next_offset?: number }>('/api/chat/search', {
      method: 'POST',
      body: JSON.stringify({ query, from, to, offset }),
      signal,
    });
  }
  conversation(ref: string, signal: AbortSignal) {
    return this.request<ConversationView>('/api/chat/conversations/' + encodeURIComponent(ref), { signal });
  }
  resolveSuggestion(session: string, id: string, save: boolean, text: string) {
    return this.post('/api/chat/suggestions/' + encodeURIComponent(id), { session, save, text });
  }
  archives(query: string): Promise<ChatArchive[]> {
    return this.request(`/api/chat/archives?${new URLSearchParams({ q: query })}`);
  }
  archiveMessages(id: string): Promise<ChatMessage[]> {
    return this.request(`/api/chat/archives/${encodeURIComponent(id)}`);
  }
  restoreArchive(id: string): Promise<{ thread: ChatThread }> {
    return this.post(`/api/chat/archives/${encodeURIComponent(id)}/restore`);
  }

  // Phone and notifications
  phone(): Promise<PhoneSetup> {
    return this.request('/api/phone');
  }
  phoneCode(): Promise<{ code: string; expires: string; link: string; qr: string }> {
    return this.post('/api/phone/code');
  }
  /** Needs no token. Trades a code from another device for one. */
  pair(code: string, name = ''): Promise<{ token: string }> {
    return this.post('/api/pair', { code, name });
  }
  addPush(name: string, subscription: PushSubscriptionJSON): Promise<PushDevice> {
    return this.post('/api/push', { name, subscription });
  }
  removePush(id: string): Promise<{ ok: boolean }> {
    return this.request('/api/push/' + encodeURIComponent(id), { method: 'DELETE' });
  }

  // Today
  resolveApproval(id: string, approved: boolean, edit?: string, lasting?: Lasting): Promise<{ ok: boolean }> {
    return this.post(`/api/approvals/${encodeURIComponent(id)}`, { approved, edit, always: lasting === 'always', auto: lasting === 'auto' });
  }
  dismissInbox(id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/inbox/${encodeURIComponent(id)}/dismiss`);
  }

  briefing(): Promise<BriefingReport> {
    return this.request('/api/briefing');
  }
  generateSummary(refresh: boolean) {
    return this.post('/api/briefing/summary', { refresh });
  }
  reviewItem(id: string, action: string) {
    return this.post('/api/briefing/' + encodeURIComponent(id), { action });
  }
  workInFolder(folder: string, path: string): Promise<{ name: string }> {
    return this.post('/api/projects/work', { folder, path });
  }
  projects(): Promise<Project[]> {
    return this.request('/api/projects');
  }
  setFolderAuto(folder: string, auto: boolean): Promise<{ ok: boolean }> {
    return this.post('/api/projects/access', { folder, auto });
  }
  saveProject(p: Partial<Project>): Promise<Project> {
    return this.post('/api/projects', p);
  }
  chatGPT(
    action: 'signin' | 'signout' | 'configure' | 'refresh' | 'cancel',
    revision: string,
    fields?: { account?: string; model?: string; background?: boolean },
  ): Promise<{ authorize?: string }> {
    return this.post('/api/chatgpt', { action, revision, ...fields });
  }
  connection(
    service: ServiceConnection,
    action: 'connect' | 'disconnect',
    fields: { client_id?: string; client_secret?: string; token?: string; drafts?: boolean } = {},
  ): Promise<{ authorize?: string }> {
    return this.post('/api/connections/' + encodeURIComponent(service.id), { ...fields, action, revision: service.revision });
  }
  configureTools(server: MCPServer, action: 'discover' | 'disconnect') {
    return this.post('/api/mcp/' + encodeURIComponent(server.id), { revision: server.revision, action });
  }
  notes(): Promise<Note[]> {
    return this.request('/api/notes');
  }
  saveNote(note: Partial<Note>): Promise<Note> {
    return this.post('/api/notes', note);
  }
  history(id: string): Promise<string[]> {
    return this.request('/api/notes/' + encodeURIComponent(id) + '/history');
  }
  version(id: string, v: string): Promise<Note> {
    return this.request('/api/notes/' + encodeURIComponent(id) + '/history/' + encodeURIComponent(v));
  }
  toggleTask(n: Pick<Note, 'id' | 'revision'>, line: number, done: boolean): Promise<Note> {
    return this.post('/api/notes/' + encodeURIComponent(n.id) + '/task', { revision: n.revision, line, done });
  }
  undoMemory(id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/memory/changes/${encodeURIComponent(id)}/undo`);
  }

  // Artifacts
  undoArtifactData(slug: string): Promise<{ ok: boolean }> {
    return this.post(`/api/artifacts/${encodeURIComponent(slug)}/data/undo`, {});
  }
  /** Oldest first. The last one is current. */
  artifactVersions(slug: string): Promise<ArtifactVersion[]> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}/versions`);
  }
  artifactVersion(slug: string, id: number): Promise<{ html: string }> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}/versions/${id}`);
  }
  restoreArtifact(slug: string, id: number): Promise<{ ok: boolean }> {
    return this.post(`/api/artifacts/${encodeURIComponent(slug)}/versions/${id}/restore`, {});
  }
  getArtifact(slug: string): Promise<ArtifactFull> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}`);
  }
  saveArtifact(
    slug: string,
    payload: { title?: string; description?: string; html: string; pinned?: boolean; refresh_prompt?: string },
  ): Promise<{ ok: boolean; artifact: ArtifactFull }> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}`, { method: 'PUT', body: JSON.stringify(payload) });
  }
  getArtifactData(slug: string): Promise<unknown> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}/data`);
  }
  putArtifactData(slug: string, data: unknown): Promise<{ ok: boolean }> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}/data`, {
      method: 'PUT',
      body: JSON.stringify(data ?? {}),
    });
  }
  /** Pins a note:ID or file:FOLDER/PATH. */
  pinFile(item: string, pinned: boolean): Promise<{ ok: boolean }> {
    return this.post('/api/folder/pin', { item, pinned });
  }
  pinArtifact(slug: string, pinned: boolean): Promise<{ ok: boolean }> {
    return this.post(`/api/artifacts/${encodeURIComponent(slug)}/pin`, { pinned });
  }
  refreshArtifact(slug: string, prompt = ''): Promise<{ session_id: string }> {
    return this.post(`/api/artifacts/${encodeURIComponent(slug)}/refresh`, { prompt });
  }
  deleteArtifact(slug: string): Promise<{ ok: boolean }> {
    return this.request(`/api/artifacts/${encodeURIComponent(slug)}`, { method: 'DELETE' });
  }

  // Settings
  updateSettings(payload: Record<string, unknown>): Promise<{ ok: boolean; settings: PublicSettings }> {
    return this.post('/api/settings', payload);
  }
  testNotify(): Promise<{ ok: boolean }> {
    return this.post('/api/notify/test');
  }
}
