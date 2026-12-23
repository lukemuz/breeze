export interface ChatAttachment {
  name: string;
  media_type: string;
  data_url?: string;
}

export interface AttachmentInput {
  name: string;
  media_type: string;
  data: string;
}

export interface ChatThread {
  id: string;
  title: string;
  preview?: string;
  updated_at?: string;
  busy?: boolean;
  empty?: boolean;
}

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

export interface SaveSuggestion {
  id: string;
  kind: 'memory' | 'note';
  title?: string;
  project?: string;
  note_id?: string;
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
}

export interface PushDevice {
  id: string;
  name: string;
  added: string;
}

export interface PhoneSetup {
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

export interface ChatMessage {
  model?: ModelChoice;
  /** Wordings of this user message, and the answers it received. */
  versions?: MessageVersions;
  replies?: MessageVersions;
  remembered?: MemoryChange[];
  suggestion?: SaveSuggestion;
  id: string;
  role: 'user' | 'assistant' | 'activity' | string;
  body: string;
  attachments?: ChatAttachment[];
  tool_name?: string;
  target?: string;
  tool_error?: boolean;
  created_at?: string;
}

export interface ChatArchive {
  id: string;
  title?: string;
  preview: string;
  created_at: string;
}

export interface ApprovalItem {
  editor?: 'prompt' | 'json' | 'note';
  edited?: boolean;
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
  kind: 'goal' | 'job' | 'notice' | string;
  goal_id?: string;
  outcome?: GoalOutcome | string;
  title: string;
  body: string;
  created_at: string;
  dismissed: boolean;
}

export interface Project {
  id: string;
  name: string;
  title: string;
  version: number;
  apps: string[] | null;
}
export type NoteAccess = 'private' | 'local' | 'selected' | 'general' | 'always';
export type Task = { line: number; text: string; due?: string; done: boolean };
export type Note = {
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
export type GoalAction = {
  previous?: string;
  verification?: string;
  target?: string;
  connector_revision?: string;
  tool?: string;
  before?: string;
  id: string;
  state: string;
  kind: string;
  folder?: string;
  mode?: string;
  input: string;
  result?: string;
  job_id?: string;
  at: string;
};
export type GoalStatus = 'waiting_approval' | 'working' | 'active' | 'paused' | 'needs_user' | 'done' | 'failed';
export type GoalOutcome = 'approval' | 'progress' | 'nothing_new' | 'needs_user' | 'done' | 'blocked' | 'error';

export interface Grant {
  mail: boolean;
  drafts: boolean;
  calendar: boolean;
}
export interface Mail {
  thread: string;
  set_aside?: boolean;
  id: string;
  subject: string;
  from: string;
  at: string;
  text?: string;
  promise?: boolean;
}
export interface Account {
  key: string;
  id: string;
  address: string;
  enabled: Grant;
  available: Grant;
  warning?: string;
  checked?: string;
  meetings: { all_day?: boolean; id: string; title: string; start: string; end?: string }[] | null;
  messages: Mail[] | null;
  follows: { message: string; title: string; due: string; reply?: string; correspondent: string }[] | null;
}
export interface BriefItem {
  section?: 'agenda' | 'news' | 'needs' | 'health' | 'later';
  all_day?: boolean;
  message?: string;
  account?: string;
  id: string;
  kind: string;
  title: string;
  detail?: string;
  at: string;
  goal?: string;
  run?: string;
  note?: string;
  revision?: string;
  line: number;
  due?: string;
  scheduled?: string;
  verified?: string;
  next?: string;
  source?: string;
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
export interface GoalRun {
  scheduled_for?: string;
  delay_reason?: string;
  evidence?: { url: string; digest?: string; preview?: string; error?: string }[];
  action?: GoalAction;
  context_revision?: string;
  id: string;
  goal_id: string;
  trigger: 'schedule' | 'manual' | 'answer' | string;
  started_at: string;
  finished_at: string;
  model?: string;
  outcome: GoalOutcome;
  summary?: string;
  question?: string;
  tool_calls?: string[];
  surfaced: boolean;
  error?: string;
  input_tokens?: number;
  output_tokens?: number;
  next_run_at?: string;
}

export interface Goal {
  daily_at?: string;
  mcp?: string[];
  passage_hash?: string;
  app?: string;
  project?: string;
  note_id?: string;
  source?: string;
  worker?: string;
  profile?: string;
  tokens_today: number;
  last_verified?: string;
  deferred_from?: string;
  last_gap?: { run_id: string; due: string; attempt: string; previous?: string; reason: string };
  action?: GoalAction;
  id: string;
  title: string;
  objective: string;
  done_when?: string;
  status: GoalStatus;
  tools: string[];
  /** Go duration strings, e.g. "6h0m0s". */
  min_interval: string;
  max_interval: string;
  next_run_at: string;
  budget: { max_tokens_per_day?: number; max_runs_per_day: number; max_iter: number };
  question?: string;
  last_run?: GoalRun;
  last_surfaced?: string;
  last_surfaced_at?: string;
  consecutive_errors: number;
  runs_today: number;
  created_by: 'user' | 'assistant' | 'migration' | string;
  created_at: string;
  updated_at: string;
  running: boolean;
}

export interface GoalDetail {
  goal: Goal;
  notes: string;
  runs: GoalRun[];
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

export interface WorkerInfo {
  share_reads?: boolean;
  id: string;
  name: string;
  binary: string;
  installed: boolean;
  binary_path?: string;
  enabled: boolean;
  mode: 'read-only' | 'plan' | 'accept-edits' | string;
  require_approval: boolean;
  /** Effective time limit for one job, in minutes. */
  timeout_minutes: number;
  description: string;
}

export interface JobItem {
  id: string;
  worker: string;
  mode: string;
  prompt: string;
  work_dir: string;
  status: 'running' | 'done' | 'failed' | 'canceled';
  last_log: string;
  summary: string;
  error: string;
  logs: string[];
  started_at: string;
  finished_at: string;
}

export interface MemoryDoc {
  key: string;
  title: string;
  content: string;
  updated_at: string;
  revision: string;
}

export interface ArtifactMeta {
  slug: string;
  title: string;
  description: string;
  pinned: boolean;
  refresh_prompt: string;
  updated_at: string;
}

export interface ArtifactFull extends ArtifactMeta {
  html: string;
}

export interface PublicSettings {
  ai_briefing: boolean;
  provider: 'chatgpt' | 'openrouter' | 'local' | 'mock' | string;
  preferred_worker?: string;
  openrouter_model: string;
  favorite_models?: string[];
  has_openrouter_api_key: boolean;
  has_local_api_key: boolean;
  local_base_url: string;
  local_model: string;
  workspace_root: string;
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
  chatgpt?: ChatGPTState;
  connections?: ServiceConnection[];
  mcp?: MCPServer[];
  connector_error?: string;
  companion_name: string;
  session_id: string;
  threads?: ChatThread[];
  chat_model?: ModelChoice & { default: boolean };
  chat_notes?: NoteRef[];
  messages: ChatMessage[];
  chat_busy: boolean;
  live_draft: string;
  live_activity: string;
  approvals: ApprovalItem[];
  pending_count: number;
  inbox: InboxItem[];
  goals: Goal[];
  workers: WorkerInfo[];
  jobs: JobItem[];
  memory: MemoryDoc[];
  artifacts: ArtifactMeta[];
  settings: PublicSettings;
  server_time: string;
}

export interface WireEvent {
  type:
    | 'connected'
    | 'token'
    | 'tool_start'
    | 'tool_end'
    | 'approval'
    | 'job'
    | 'artifact_updated'
    | 'goal_run'
    | 'notes_changed'
    | 'state_changed'
    | 'turn_done'
    | 'turn_error';
  session_id?: string;
  goal_id?: string;
  text?: string;
  tool_name?: string;
  detail?: string;
  seq: number;
  time: string;
}

export const MAIN_SESSION = 'main';

export interface GoalCreate {
  daily_at?: string;
  mcp?: string[];
  passage?: string;
  app?: string;
  project?: string;
  note_id?: string;
  source?: string;
  profile?: string;
  worker?: string;
  budget?: { max_runs_per_day: number; max_tokens_per_day: number };
  title?: string;
  objective: string;
  done_when?: string;
  tools?: string[];
  check_every?: string;
  max_interval?: string;
}

export interface GoalPatch {
  daily_at?: string;
  mcp?: string[];
  title?: string;
  objective?: string;
  done_when?: string;
  status?: 'active' | 'paused' | 'done';
  tools?: string[];
  min_interval?: string;
  max_interval?: string;
  notes?: string;
}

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
    const res = await fetch(`${this.baseUrl}${path}`, { ...init, headers });
    const data = await res.json().catch(() => ({}));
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

  getState(session = MAIN_SESSION): Promise<BreezeState> {
    return this.request('/api/state?session=' + encodeURIComponent(session));
  }

  // Chat
  sendChat(
    message: string,
    session = MAIN_SESSION,
    mcp: string[] = [],
    attachments: AttachmentInput[] = [],
  ): Promise<{ ok: boolean; error?: string }> {
    return this.post('/api/chat', {
      session_id: session,
      message,
      mcp,
      attachments: attachments.length ? attachments : undefined,
      sync: false,
    });
  }
  retryChat(session: string, mcp: string[], model?: ModelChoice): Promise<{ ok: boolean }> {
    return this.post('/api/chat/retry', { session_id: session, mcp, ...model });
  }
  setChatModel(session: string, model?: ModelChoice): Promise<{ ok: boolean }> {
    return this.post('/api/chat/model', { session_id: session, ...model });
  }
  models(): Promise<{ models: ModelOption[]; problem?: string }> {
    return this.request('/api/models');
  }
  cancelChat(session = MAIN_SESSION): Promise<{ ok: boolean; stopped: boolean }> {
    return this.post('/api/chat/cancel', { session_id: session });
  }
  showVersion(session: string, message: string): Promise<{ ok: boolean }> {
    return this.post('/api/chat/version', { session_id: session, message_id: message });
  }
  createThread(title = '', note_ids: string[] = []): Promise<{ ok: boolean; thread: ChatThread }> {
    return this.post('/api/chat/threads', { title, note_ids });
  }
  renameThread(id: string, title: string): Promise<{ ok: boolean }> {
    return this.request(`/api/chat/threads/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ title }) });
  }
  editChat(session: string, message: string, text: string, mcp: string[]): Promise<{ ok: boolean }> {
    return this.post('/api/chat/edit', { session_id: session, message_id: message, text, mcp });
  }
  setChatNotes(session: string, note_ids: string[]): Promise<{ ok: boolean }> {
    return this.post('/api/chat/notes', { session_id: session, note_ids });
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
    return this.request<{hits: ConversationHit[]; next_offset?: number}>('/api/chat/search', {
      method: 'POST', body: JSON.stringify({ query, from, to, offset }), signal,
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
  pair(code: string): Promise<{ token: string }> {
    return this.post('/api/pair', { code });
  }
  addPush(name: string, subscription: PushSubscriptionJSON): Promise<PushDevice> {
    return this.post('/api/push', { name, subscription });
  }
  removePush(id: string): Promise<{ ok: boolean }> {
    return this.request('/api/push/' + encodeURIComponent(id), { method: 'DELETE' });
  }

  // Today
  resolveApproval(id: string, approved: boolean, edit?: string): Promise<{ ok: boolean }> {
    return this.post(`/api/approvals/${encodeURIComponent(id)}`, { approved, edit });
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
  receipt(goal: string, run: string): Promise<GoalRun> {
    return this.request('/api/goals/' + encodeURIComponent(goal) + '/runs/' + encodeURIComponent(run));
  }
  projects(): Promise<Project[]> {
    return this.request('/api/projects');
  }
  saveProject(p: Partial<Project>): Promise<Project> {
    return this.post('/api/projects', p);
  }
  accounts(key = '', id = ''): Promise<Account[]> {
    return this.request('/api/accounts?' + new URLSearchParams({ account: key, message: id }));
  }
  account(key: string, action: string, data: Record<string, unknown> = {}) {
    return this.post('/api/accounts', { ...data, key, action });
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
  reviseAction(g: Goal, input: string) {
    return this.post('/api/goals/' + encodeURIComponent(g.id) + '/actions/' + encodeURIComponent(g.action!.id) + '/revise', { input });
  }
  resolveAction(g: Goal, approved: boolean, reason: string) {
    return this.post('/api/goals/' + encodeURIComponent(g.id) + '/actions/' + encodeURIComponent(g.action!.id), { approved, reason });
  }
  messageGoal(id: string, message: string): Promise<{ queued?: boolean }> {
    return this.post('/api/goals/' + encodeURIComponent(id) + '/thread', { message });
  }

  // Goals
  createGoal(goal: GoalCreate): Promise<{ ok: boolean; goal: Goal }> {
    return this.post('/api/goals', goal);
  }
  getGoal(id: string): Promise<GoalDetail> {
    return this.request(`/api/goals/${encodeURIComponent(id)}`);
  }
  updateGoal(id: string, patch: GoalPatch): Promise<{ ok: boolean; goal: Goal }> {
    return this.request(`/api/goals/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) });
  }
  deleteGoal(id: string): Promise<{ ok: boolean }> {
    return this.request(`/api/goals/${encodeURIComponent(id)}`, { method: 'DELETE' });
  }
  runGoal(id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/goals/${encodeURIComponent(id)}/run`);
  }
  answerGoal(id: string, answer: string): Promise<{ ok: boolean }> {
    return this.post(`/api/goals/${encodeURIComponent(id)}/answer`, { answer });
  }

  // Workers
  runWorker(worker: string, prompt: string, workDir = ''): Promise<{ ok: boolean }> {
    return this.post('/api/workers/run', { worker, prompt, work_dir: workDir });
  }
  cancelJob(id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/jobs/${encodeURIComponent(id)}/cancel`);
  }

  // Memory
  getMemory(key: string): Promise<MemoryDoc> {
    return this.request(`/api/memory/${encodeURIComponent(key)}`);
  }
  saveMemory(key: string, content: string, revision: string): Promise<{ ok: boolean }> {
    return this.post(`/api/memory/${encodeURIComponent(key)}`, { content, revision });
  }
  memoryChanges(key: string): Promise<MemoryChange[]> {
    return this.request(`/api/memory/${encodeURIComponent(key)}/changes`);
  }
  undoMemory(key: string, id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/memory/${encodeURIComponent(key)}/changes/${encodeURIComponent(id)}/undo`);
  }

  // Artifacts
  undoArtifact(slug: string, kind: 'html' | 'data') {
    return this.post('/api/artifacts/' + encodeURIComponent(slug) + '/undo/' + kind, {});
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
  pinArtifact(slug: string, pinned: boolean): Promise<{ ok: boolean }> {
    return this.post(`/api/artifacts/${encodeURIComponent(slug)}/pin`, { pinned });
  }
  refreshArtifact(slug: string, prompt = ''): Promise<{ ok: boolean }> {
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
