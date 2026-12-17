export interface ChatMessage {
  id: string;
  role: 'user' | 'assistant' | 'activity' | string;
  body: string;
  tool_name?: string;
  created_at?: string;
}

export interface ApprovalItem {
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

export type GoalStatus = 'active' | 'paused' | 'needs_user' | 'done' | 'failed';
export type GoalOutcome = 'progress' | 'nothing_new' | 'needs_user' | 'done' | 'blocked' | 'error';

export interface GoalRun {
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
  budget: { max_runs_per_day: number; max_iter: number };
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

export interface WorkerInfo {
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
  provider: 'openrouter' | 'local' | 'mock' | string;
  openrouter_model: string;
  has_openrouter_api_key: boolean;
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
  title?: string;
  objective: string;
  done_when?: string;
  tools?: string[];
  check_every?: string;
  max_interval?: string;
}

export interface GoalPatch {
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

  getState(): Promise<BreezeState> {
    return this.request('/api/state');
  }

  // Chat
  sendChat(message: string): Promise<{ ok: boolean; error?: string }> {
    return this.post('/api/chat', { session_id: MAIN_SESSION, message, sync: false });
  }
  cancelChat(): Promise<{ ok: boolean; stopped: boolean }> {
    return this.post('/api/chat/cancel');
  }
  clearChat(): Promise<{ ok: boolean }> {
    return this.post('/api/chat/clear', { session_id: MAIN_SESSION });
  }

  // Today
  resolveApproval(id: string, approved: boolean): Promise<{ ok: boolean }> {
    return this.post(`/api/approvals/${encodeURIComponent(id)}`, { approved });
  }
  dismissInbox(id: string): Promise<{ ok: boolean }> {
    return this.post(`/api/inbox/${encodeURIComponent(id)}/dismiss`);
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
