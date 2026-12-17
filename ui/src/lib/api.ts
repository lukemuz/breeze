export interface ChatMessage {
  id: string;
  role: 'user' | 'assistant' | 'activity' | string;
  body: string;
  tool_name?: string;
  target?: string;
  tool_error?: boolean;
  created_at?: string;
}

export interface ChatArchive {
  id: string;
  preview: string;
  created_at: string;
  legacy?: boolean;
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
export type NoteAccess = 'private' | 'local' | 'selected' | 'general';
export type Task = { line: number; text: string; due?: string; done: boolean };
export type Note = {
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
export interface Comparison {
  variant: string;
  currency: string;
  ceiling: number;
  urls: string[];
  exclude?: string[];
  until?: string;
  once?: boolean;
  earliest?: string;
  latest?: string;
  decision?: string;
}
export interface Offer {
  url: string;
  seller: string;
  variant: string;
  currency: string;
  price: number;
  extras: number;
  stock: string;
  checked: string;
  error?: string;
  assessment: string;
  depart?: string;
  arrive?: string;
  baggage?: string;
  cancel_by?: string;
}
export interface GoalRun {
  offers?: Offer[];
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

export interface FarePreview {
  target: string;
  input: string;
  token: string;
}
export interface Goal {
  daily_at?: string;
  mcp?: string[];
  inquiry?: { id: string; input: string; status: string; connector: string; at: string; reference?: string; problem?: string };
  comparison?: Comparison;
  passage_hash?: string;
  app?: string;
  connector?: string;
  project?: string;
  note_id?: string;
  source?: string;
  worker?: string;
  profile?: string;
  tokens_today: number;
  last_verified?: string;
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
  provider: 'chatgpt' | 'openrouter' | 'local' | 'mock' | string;
  preferred_worker?: string;
  openrouter_model: string;
  has_openrouter_api_key: boolean;
  has_local_api_key: boolean;
  local_base_url: string;
  local_model: string;
  workspace_root: string;
  companion_name: string;
  notify: {
    ntfy_url: string;
    has_ntfy_token: boolean;
    include_details: boolean;
    quiet_start: string;
    quiet_end: string;
  };
}

export interface BreezeState {
  chatgpt?: ChatGPTState;
  connections?: ServiceConnection[];
  mcp?: MCPServer[];
  connectors?: { id: string; tool: string; description: string }[];
  connector_error?: string;
  companion_name: string;
  session_id: string;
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
  connector?: string;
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
  sendChat(message: string, session = MAIN_SESSION, mcp: string[] = []): Promise<{ ok: boolean; error?: string }> {
    return this.post('/api/chat', { session_id: session, message, mcp, sync: false });
  }
  cancelChat(session = MAIN_SESSION): Promise<{ ok: boolean; stopped: boolean }> {
    return this.post('/api/chat/cancel', { session_id: session });
  }
  clearChat(session = MAIN_SESSION): Promise<{ ok: boolean }> {
    return this.post('/api/chat/clear', { session_id: session });
  }

  archives(session: string, query: string): Promise<ChatArchive[]> {
    return this.request(`/api/chat/archives?${new URLSearchParams({ session, q: query })}`);
  }
  archiveMessages(session: string, id: string): Promise<ChatMessage[]> {
    return this.request(`/api/chat/archives/${encodeURIComponent(id)}?session=${encodeURIComponent(session)}`);
  }
  resumeArchive(session: string, id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/chat/archives/${encodeURIComponent(id)}/resume?session=${encodeURIComponent(session)}`);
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
  inquiry(g: string, connector: string, approval = ''): Promise<FarePreview> {
    return this.post('/api/goals/' + encodeURIComponent(g) + '/inquiry', { connector, approval });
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
  saveMemory(key: string, content: string): Promise<{ ok: boolean }> {
    return this.post(`/api/memory/${encodeURIComponent(key)}`, { content });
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
