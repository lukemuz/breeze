package artifacts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Meta describes one living HTML artifact stored under ~/.breeze/artifacts/.
type Meta struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Pinned        bool   `json:"pinned"`
	RefreshPrompt string `json:"refresh_prompt"`
	UpdatedAt     string `json:"updated_at"`
}

// Artifact pairs Meta with its full HTML source.
type Artifact struct {
	Meta
	HTML string `json:"html"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// SanitizeSlug normalizes an arbitrary title or slug into a safe filename slug.
func SanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 60 {
		out = strings.Trim(out[:60], "-")
	}
	if out == "" {
		return "artifact"
	}
	return out
}

// Store persists living HTML artifacts + metadata + optional interactive JSON state on disk.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// Open initializes dataDir/artifacts and seeds helpful starter dashboards if empty.
func Open(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "artifacts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// Seed starters only once: deleting them should not bring them back.
	marker := filepath.Join(dir, ".seeded")
	_, markerErr := os.Stat(marker)
	hasAny := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".html") {
			hasAny = true
			break
		}
	}
	if !hasAny && errors.Is(markerErr, os.ErrNotExist) {
		_, _ = s.Put(Meta{
			Slug:          "focus-board",
			Title:         "Focus & Tasks",
			Description:   "Interactive personal task board & daily focus list backed by Breeze storage.",
			Pinned:        true,
			RefreshPrompt: "Review my memory/profile.md and memory/loops.md and refresh this Focus & Tasks HTML dashboard with my current priorities while keeping its clean dark aesthetic and interactive persistence.",
		}, starterFocusBoardHTML)

		_, _ = s.Put(Meta{
			Slug:          "week-planner",
			Title:         "Week Planner",
			Description:   "Calm 7-day personal schedule and weekly intentions grid.",
			Pinned:        true,
			RefreshPrompt: "Review my memory/loops.md and profile.md and update this Week Planner HTML artifact with upcoming milestones and reminders while preserving interactive day notes.",
		}, starterWeekPlannerHTML)
	}
	if errors.Is(markerErr, os.ErrNotExist) {
		_ = os.WriteFile(marker, []byte("starter artifacts seeded\n"), 0o600)
	}
	return s, nil
}

func (s *Store) paths(slug string) (htmlPath, metaPath, dataPath string, err error) {
	if !slugRe.MatchString(slug) {
		return "", "", "", fmt.Errorf("invalid artifact slug %q", slug)
	}
	return filepath.Join(s.dir, slug+".html"),
		filepath.Join(s.dir, slug+".meta.json"),
		filepath.Join(s.dir, slug+".data.json"),
		nil
}

// List returns metadata for all artifacts (pinned first, then newest updated).
func (s *Store) List() ([]Meta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Meta
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		slug := strings.TrimSuffix(e.Name(), ".html")
		m, err := s.readMetaLocked(slug)
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	if out == nil {
		out = []Meta{}
	}
	return out, nil
}

func (s *Store) readMetaLocked(slug string) (Meta, error) {
	htmlPath, metaPath, _, err := s.paths(slug)
	if err != nil {
		return Meta{}, err
	}
	info, err := os.Stat(htmlPath)
	if err != nil {
		return Meta{}, err
	}
	m := Meta{
		Slug:      slug,
		Title:     slug,
		UpdatedAt: info.ModTime().UTC().Format(time.RFC3339),
	}
	if b, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(b, &m)
		m.Slug = slug
		if m.Title == "" {
			m.Title = slug
		}
		if m.UpdatedAt == "" {
			m.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
	}
	return m, nil
}

// Get loads one artifact's metadata and HTML.
func (s *Store) Get(slug string) (Artifact, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	htmlPath, _, _, err := s.paths(slug)
	if err != nil {
		return Artifact{}, err
	}
	b, err := os.ReadFile(htmlPath)
	if err != nil {
		return Artifact{}, err
	}
	m, err := s.readMetaLocked(slug)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{Meta: m, HTML: string(b)}, nil
}

// Put atomically creates or updates an HTML artifact and its metadata.
func (s *Store) Put(meta Meta, html string) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slug := SanitizeSlug(meta.Slug)
	if meta.Slug == "" {
		slug = SanitizeSlug(meta.Title)
	}
	htmlPath, metaPath, _, err := s.paths(slug)
	if err != nil {
		return Artifact{}, err
	}

	// Preserve existing metadata fields if updating HTML only.
	if existing, err := s.readMetaLocked(slug); err == nil {
		if meta.Title == "" {
			meta.Title = existing.Title
		}
		if meta.Description == "" {
			meta.Description = existing.Description
		}
		if meta.RefreshPrompt == "" {
			meta.RefreshPrompt = existing.RefreshPrompt
		}
	}

	meta.Slug = slug
	if meta.Title == "" {
		meta.Title = slug
	}
	meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := atomicWrite(htmlPath, []byte(html)); err != nil {
		return Artifact{}, err
	}
	mb, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return Artifact{}, err
	}
	if err := atomicWrite(metaPath, append(mb, '\n')); err != nil {
		return Artifact{}, err
	}
	return Artifact{Meta: meta, HTML: html}, nil
}

// SetPinned toggles sidebar pinning on an artifact.
func (s *Store) SetPinned(slug string, pinned bool) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, metaPath, _, err := s.paths(slug)
	if err != nil {
		return Meta{}, err
	}
	m, err := s.readMetaLocked(slug)
	if err != nil {
		return Meta{}, err
	}
	m.Pinned = pinned
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Meta{}, err
	}
	if err := atomicWrite(metaPath, append(mb, '\n')); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// Delete removes an artifact's HTML, metadata, and data files.
func (s *Store) Delete(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	htmlPath, metaPath, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	for _, p := range []string{htmlPath, metaPath, dataPath} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// GetData returns the optional persisted JSON blob for an interactive HTML artifact.
func (s *Store) GetData(slug string) (json.RawMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, _, dataPath, err := s.paths(slug)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(dataPath)
	if errors.Is(err, os.ErrNotExist) {
		return json.RawMessage(`{}`), nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(b), nil
}

// PutData saves a JSON state blob for an interactive HTML artifact.
func (s *Store) PutData(slug string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, dataPath, err := s.paths(slug)
	if err != nil {
		return err
	}
	if !json.Valid(raw) {
		return errors.New("artifact data must be valid JSON")
	}
	return atomicWrite(dataPath, raw)
}

func atomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

const starterFocusBoardHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Focus &amp; Tasks</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0; padding: 28px 24px 48px;
    background: #0d0e11; color: #f4f4f5;
    font: 14px/1.5 -apple-system, BlinkMacSystemFont, "Inter", "Segoe UI", sans-serif;
  }
  .wrap { max-width: 780px; margin: 0 auto; }
  h1 { margin: 0; font-size: 22px; font-weight: 600; letter-spacing: -0.02em; }
  .sub { margin: 4px 0 22px; color: #a1a1aa; font-size: 13px; }
  .grid { display: grid; gap: 16px; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); }
  .card {
    background: #14161b; border: 1px solid #27272a; border-radius: 16px; padding: 18px;
  }
  .card h2 {
    margin: 0 0 12px; font-size: 12px; text-transform: uppercase; letter-spacing: 0.08em; color: #f59e0b;
  }
  .row { display: flex; gap: 8px; margin-bottom: 12px; }
  input[type=text] {
    flex: 1; background: #0d0e11; border: 1px solid #27272a; border-radius: 10px;
    color: #f4f4f5; padding: 8px 11px; font-size: 13px; outline: none;
  }
  input[type=text]:focus { border-color: rgba(245, 158, 11, 0.6); }
  button {
    background: #f59e0b; color: #09090b; border: 0; border-radius: 10px;
    padding: 8px 13px; font-weight: 600; font-size: 12px; cursor: pointer;
  }
  button.ghost {
    background: transparent; color: #71717a; padding: 4px 7px; font-weight: 500;
  }
  button.ghost:hover { color: #f87171; }
  ul { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 8px; }
  li {
    display: flex; align-items: center; gap: 10px; padding: 9px 11px;
    background: #0d0e11; border: 1px solid #20222a; border-radius: 10px;
  }
  li.done span { text-decoration: line-through; color: #71717a; }
  li span { flex: 1; font-size: 13.5px; }
  input[type=checkbox] { accent-color: #f59e0b; width: 16px; height: 16px; cursor: pointer; }
  .meta { margin-top: 12px; font-size: 11px; color: #71717a; display: flex; justify-content: space-between; }
  .loop-item { font-size: 13px; color: #d4d4d8; padding: 7px 10px; background: #0d0e11; border-radius: 10px; border: 1px solid #20222a; }
</style>
</head>
<body>
<div class="wrap">
  <h1>Focus &amp; Tasks</h1>
  <p class="sub">Changes save to Breeze on disk and stay readable by your assistant.</p>
  <div class="grid">
    <div class="card">
      <h2>Today's Priorities</h2>
      <form class="row" id="add-form">
        <input id="task-input" type="text" placeholder="Add a priority..." autocomplete="off" />
        <button type="submit">Add</button>
      </form>
      <ul id="task-list"></ul>
      <div class="meta">
        <span id="count-label">0 remaining</span>
        <span id="save-status">Synced</span>
      </div>
    </div>
    <div class="card">
      <h2>Open Loops (from loops.md)</h2>
      <ul id="loops-list"></ul>
    </div>
  </div>
</div>
<script>
let state = {
  tasks: [
    { id: 't1', text: 'Pick 1-2 real personal routines to automate with Breeze', done: false },
    { id: 't2', text: 'Ask Breeze to generate a custom HTML dashboard for a project', done: false }
  ]
};

async function loadAll() {
  try {
    const d = await breeze.getData();
    if (d && Array.isArray(d.tasks)) state = d;
  } catch {}
  try {
    const loops = await breeze.readMemory('loops');
    {
      const lines = (loops || '').split('\n')
        .map(s => s.trim())
        .filter(s => s.startsWith('- '));
      const el = document.getElementById('loops-list');
      el.innerHTML = lines.length
        ? lines.map(l => '<li class="loop-item">' + escapeHtml(l.replace(/^- (\[[ xX]\] )?/, '')) + '</li>').join('')
        : '<li class="loop-item" style="color:#71717a">No open loops in loops.md yet.</li>';
    }
  } catch {}
  render();
}

async function persist() {
  document.getElementById('save-status').textContent = 'Saving...';
  try {
    await breeze.setData(state);
    document.getElementById('save-status').textContent = 'Saved';
  } catch {
    document.getElementById('save-status').textContent = 'Not saved';
  }
}

function escapeHtml(s) {
  return s.replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
}

function render() {
  const ul = document.getElementById('task-list');
  ul.innerHTML = '';
  for (const t of state.tasks) {
    const li = document.createElement('li');
    if (t.done) li.className = 'done';
    li.innerHTML = '<input type="checkbox" ' + (t.done ? 'checked' : '') + ' /><span>' + escapeHtml(t.text) + '</span><button class="ghost" type="button">✕</button>';
    li.querySelector('input').onchange = (e) => { t.done = e.target.checked; render(); persist(); };
    li.querySelector('button').onclick = () => { state.tasks = state.tasks.filter(x => x.id !== t.id); render(); persist(); };
    ul.appendChild(li);
  }
  const left = state.tasks.filter(t => !t.done).length;
  document.getElementById('count-label').textContent = left + ' remaining';
}

document.getElementById('add-form').onsubmit = (e) => {
  e.preventDefault();
  const inp = document.getElementById('task-input');
  const v = inp.value.trim();
  if (!v) return;
  state.tasks.unshift({ id: 't' + Date.now(), text: v, done: false });
  inp.value = '';
  render();
  persist();
};

loadAll();
</script>
</body>
</html>
`

const starterWeekPlannerHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Week Planner</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0; padding: 26px 22px 48px;
    background: #0d0e11; color: #f4f4f5;
    font: 14px/1.45 -apple-system, BlinkMacSystemFont, "Inter", "Segoe UI", sans-serif;
  }
  .wrap { max-width: 1020px; margin: 0 auto; }
  .top { display: flex; justify-content: space-between; align-items: baseline; margin-bottom: 18px; }
  h1 { margin: 0; font-size: 22px; font-weight: 600; letter-spacing: -0.02em; }
  .status { font-size: 12px; color: #71717a; }
  .days { display: grid; gap: 12px; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); }
  .day {
    background: #14161b; border: 1px solid #27272a; border-radius: 14px; padding: 14px;
    display: flex; flex-direction: column; gap: 8px;
  }
  .day.today { border-color: rgba(245, 158, 11, 0.55); background: rgba(245, 158, 11, 0.04); }
  .day-head { display: flex; justify-content: space-between; font-size: 12px; font-weight: 600; color: #e4e4e7; }
  .day.today .day-head { color: #fbbf24; }
  textarea {
    width: 100%; min-height: 110px; resize: vertical;
    background: #0d0e11; border: 1px solid #20222a; border-radius: 10px;
    color: #e4e4e7; padding: 9px 10px; font: 13px/1.5 inherit; outline: none;
  }
  textarea:focus { border-color: rgba(245, 158, 11, 0.5); }
</style>
</head>
<body>
<div class="wrap">
  <div class="top">
    <h1>Week Planner</h1>
    <span class="status" id="status">Synced</span>
  </div>
  <div class="days" id="days"></div>
</div>
<script>
const NAMES = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
const todayIdx = (new Date().getDay() + 6) % 7;
let notes = {};
let saveTimer = null;

async function init() {
  try {
    const d = await breeze.getData();
    if (d && typeof d === 'object') notes = d;
  } catch {}
  const grid = document.getElementById('days');
  grid.innerHTML = '';
  NAMES.forEach((name, idx) => {
    const card = document.createElement('div');
    card.className = 'day' + (idx === todayIdx ? ' today' : '');
    card.innerHTML = '<div class="day-head"><span>' + name + '</span><span>' + (idx === todayIdx ? 'Today' : '') + '</span></div>';
    const ta = document.createElement('textarea');
    ta.placeholder = 'Key focus, meetings, errands...';
    ta.value = notes[name] || '';
    ta.oninput = () => {
      notes[name] = ta.value;
      document.getElementById('status').textContent = 'Saving...';
      clearTimeout(saveTimer);
      saveTimer = setTimeout(save, 400);
    };
    card.appendChild(ta);
    grid.appendChild(card);
  });
}

async function save() {
  try {
    await breeze.setData(notes);
    document.getElementById('status').textContent = 'Saved';
  } catch {
    document.getElementById('status').textContent = 'Not saved';
  }
}

init();
</script>
</body>
</html>
`
