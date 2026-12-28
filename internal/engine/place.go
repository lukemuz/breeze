package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/luft"
)

// Any chat can pick up a linked folder partway through, and another one later.
// The model asks once for each. From then on it changes files and runs
// commands there, whichever model answers. A chat that was started in a linked
// folder already works there.

const (
	workTool = "work_in"
	// maxMoves is how often one reply may change where it works.
	maxMoves = 6
)

var (
	errNoWork   = errors.New("no folder is picked up yet. Call " + workTool + " with the folder first")
	errMoved    = errors.New("the chat moved to another folder. Go on there")
	errUnlinked = errors.New("this folder is no longer linked")
)

// placeOf is the linked folder a chat works in: the one it picked up, or its
// own. It is empty if there is none, or it is no longer linked.
func (e *Engine) placeOf(c chats.Chat) string {
	for _, name := range []string{c.Place, c.Folder} {
		if name != "" {
			if _, err := e.FolderPath(name, true); err == nil {
				return name
			}
		}
	}
	return ""
}

// place is where a chat works now. A reply can be somewhere else than the
// chat was left, such as a check that began in another folder.
func (e *Engine) place(session string) string {
	session = cmp.Or(session, MainSession)
	e.mu.Lock()
	if turn := e.turns[session]; turn != nil {
		defer e.mu.Unlock()
		return turn.place
	}
	e.mu.Unlock()
	c, err := e.chat(context.Background(), session)
	if err != nil {
		return ""
	}
	return e.placeOf(c)
}

// workPlace opens the folder a chat works in.
func (e *Engine) workPlace(session string) (linkedFolder, error) {
	place := e.place(session)
	if place == "" {
		return linkedFolder{}, errNoWork
	}
	f, err := e.workFolder(session, place)
	if err != nil {
		err = errUnlinked
	}
	return f, err
}

// workAccess reports whether a standing permission is about work in a folder,
// and not about a connected service.
func workAccess(id string) bool {
	kind, _, _ := strings.Cut(id, ":")
	return id == editAccess || kind == "run" || kind == "run outside" || kind == "agent" || strings.HasPrefix(kind, "agent ")
}

// accessIn is what the user allowed a chat in one folder. Its own folder keeps
// that with the chat. Nothing carries over from one folder to another.
func accessIn(c chats.Chat, place string) chats.Access {
	if place == "" || place == c.Folder {
		return chats.Access{Auto: c.Auto, Allowed: c.Allowed}
	}
	a := c.Places[place]
	return chats.Access{Auto: a.Auto, Allowed: append(services(c.Allowed), a.Allowed...)}
}

// services are the permissions for connected services, which hold anywhere.
func services(allowed []string) []string {
	return slices.DeleteFunc(slices.Clone(allowed), workAccess)
}

// changeAccess edits what a chat may do in the folder it works in.
func (e *Engine) changeAccess(ctx context.Context, session string, change func(*chats.Access)) error {
	place := e.place(session)
	return e.changeChat(ctx, session, func(c *chats.Chat) error {
		if place == "" || place == c.Folder {
			a := chats.Access{Auto: c.Auto, Allowed: slices.Clone(c.Allowed)}
			change(&a)
			c.Auto, c.Allowed = a.Auto, a.Allowed
			return nil
		}
		if _, ok := c.Places[place]; !ok {
			return errNoWork
		}
		a := c.Places[place]
		a.Allowed = slices.Clone(a.Allowed)
		change(&a)
		setPlace(c, place, a)
		return nil
	})
}

func setPlace(c *chats.Chat, place string, a chats.Access) {
	places := map[string]chats.Access{place: a}
	for name, old := range c.Places {
		if name != place {
			places[name] = old
		}
	}
	c.Places = places
}

// target is a folder a model asked for. path leads to a project inside folder
// that the user did not open yet.
type target struct{ folder, path string }

// findFolder understands what a model calls a folder: the name of a linked
// one, a path that starts with it or with its directory, or the name of a
// project inside one.
func (e *Engine) findFolder(name string) (target, error) {
	list := e.linkedFolders()
	if len(list) == 0 {
		return target{}, errors.New(noFolders)
	}
	name = strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(name)), "./"), "/")
	name = strings.ReplaceAll(name, " / ", "/") // The way the app shows a project inside a folder.
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			name = filepath.ToSlash(filepath.Join(home, rest))
		}
	}
	if filepath.IsAbs(name) {
		for _, f := range list {
			if rel, err := inFolder(f.root, name); err == nil {
				return e.projectAt(f, filepath.ToSlash(rel))
			}
		}
	}
	first, rest, _ := strings.Cut(name, "/")
	for _, f := range list {
		if strings.EqualFold(f.key, first) || f.folder == first {
			return e.projectAt(f, cmp.Or(rest, "."))
		}
	}
	// "breeze" may be a project inside a linked "Projects".
	var found []target
	if all, err := e.Projects.List(nil, true); err == nil {
		for _, p := range all {
			if p.Parent != "" && p.Root != "" && !p.Closed && strings.EqualFold(p.Title, name) {
				found = append(found, target{folder: p.Name})
			}
		}
	}
	for _, f := range list {
		if t, err := e.projectAt(f, name); err == nil && !slices.Contains(found, t) {
			found = append(found, t)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	return target{}, fmt.Errorf("no linked folder is called %q. The linked folders are: %s. A project inside one is a path, such as %s/project. To add another, the user can choose Add existing folder in the sidebar on their computer", oneLine(name, 80), folderKeys(list), list[0].key)
}

// projectAt finds the project that a path in a linked folder belongs to. In a
// Git repository that is the whole repository, not a directory of its code.
func (e *Engine) projectAt(f linkedFolder, path string) (target, error) {
	here := target{folder: f.folder}
	if path == "." || path == "" || isRepo(f.root) {
		if path != "." && path != "" {
			if _, err := e.Preview(f.folder, path); err != nil {
				return target{}, errRoot
			}
		}
		return here, nil
	}
	if view, err := e.Preview(f.folder, path); err != nil || view.Revision != "" {
		return target{}, errRoot
	}
	parts := strings.Split(path, "/")
	for i := range parts {
		if isRepo(filepath.Join(f.root, filepath.Join(parts[:i+1]...))) {
			parts = parts[:i+1]
			break
		}
	}
	list, err := e.Projects.List(nil, true)
	if err != nil {
		return target{}, err
	}
	// Projects that are already open have a name of their own.
	for len(parts) > 0 {
		at := slices.IndexFunc(list, func(p projects.Project) bool {
			return p.Parent == here.folder && p.Subdir == parts[0] && !p.Closed
		})
		if at < 0 {
			break
		}
		here.folder, parts = list[at].Name, parts[1:]
	}
	here.path = strings.Join(parts, "/")
	return here, nil
}

func isRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// workBinding lets a model pick up a folder in the middle of a chat.
func (e *Engine) workBinding(session string) luft.ToolBinding {
	type input struct {
		Folder string `json:"folder"`
		Why    string `json:"why"`
	}
	t, fn := luft.NewTypedTool(workTool,
		"Work in one of the user's linked folders from here on, to change its files or run commands there. The user is asked the first time in each chat. Call it as soon as the request needs that, without asking in your reply first. Call it again to go on in another folder.",
		luft.Object(
			luft.String("folder", "Name of a linked folder, or the path of a project inside one, such as Projects/website", luft.Required()),
			luft.String("why", "What you will do there, in a few plain words the user sees when they are asked", luft.Required()),
		),
		func(ctx context.Context, in input) (string, error) { return e.workIn(ctx, session, in.Folder, in.Why) })
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "place"}}
}

func (e *Engine) workIn(ctx context.Context, session, name, why string) (string, error) {
	c, err := e.chat(ctx, session)
	if err != nil {
		return "", err
	}
	if c.Task != nil && c.Task.Copy != "" {
		return "", errors.New("this task works in its own copy of the project. Finish there")
	}
	to, err := e.findFolder(name)
	if err != nil {
		return "", err
	}
	turn := e.turn(session)
	if turn == nil {
		return "", errors.New("this only works while answering")
	}
	if to.path == "" && e.place(session) == to.folder {
		return "You already work there.", nil
	}
	e.mu.Lock()
	moves := turn.moves
	e.mu.Unlock()
	if moves >= maxMoves {
		return "", errors.New("you changed folders too often in this reply. Finish here, or start a background task there")
	}
	_, known := c.Places[to.folder]
	if known = to.path == "" && (known || to.folder == c.Folder); !known {
		title := e.Projects.DisplayPath(to.folder)
		if to.path != "" {
			title += " / " + strings.ReplaceAll(to.path, "/", " / ")
		}
		about, auto := "It still asks before each change and command.", to.path == "" && e.folderAuto(to.folder)
		if auto {
			about = "You set this folder to Approve for me, so it asks only about what that does not cover."
		}
		item, err := e.Approvals.Ask(ctx, approvals.Item{SessionID: session, Tool: workTool, Title: "Work in " + oneLine(title, 160) + "?", Detail: oneLine(why, 300) + "\n" + about, CanAuto: !auto}, nil)
		if err != nil {
			return "", err
		}
		if item.Status != approvals.StatusApproved {
			return "", errDeclined
		}
		if to.path != "" {
			p, err := e.WorkInFolder(to.folder, to.path)
			if err != nil {
				return "", err
			}
			to = target{folder: p.Name}
		}
		// The folder may have been unlinked while the question waited.
		if _, err := e.FolderPath(to.folder, true); err != nil {
			return "", err
		}
		if err := e.changeChat(ctx, session, func(c *chats.Chat) error {
			if to.folder != c.Folder {
				setPlace(c, to.folder, chats.Access{Auto: item.Auto || e.folderAuto(to.folder)})
			}
			return nil
		}); err != nil {
			return "", err
		}
	}
	if !turn.wake {
		// A check goes back to where the user left the chat.
		if err := e.changeChat(ctx, session, func(c *chats.Chat) error {
			if c.Place = to.folder; to.folder == c.Folder {
				c.Place = ""
			}
			return nil
		}); err != nil {
			return "", err
		}
	}
	e.mu.Lock()
	turn.place = to.folder
	turn.moves++
	e.mu.Unlock()
	notes, err := e.folderNotes(turn, 4<<10)
	if err != nil {
		return "", err
	}
	// A tool's result has less room than the start of a chat.
	return "You now work in " + e.Projects.DisplayPath(to.folder) + ".\nThis replaces what was said before about where this chat works.\n" + e.placePrompt(session, 8<<10) + notes, nil
}

// placeNotice repeats where a chat works once that changed, because earlier
// messages may say something else.
func (e *Engine) placeNotice(turn *chatTurn, moved bool, path []chats.Message) string {
	moved = moved || slices.ContainsFunc(path, func(m chats.Message) bool {
		return slices.ContainsFunc(m.Content, func(b luft.ContentBlock) bool { return b.Type == luft.TypeToolUse && b.Name == workTool })
	})
	switch {
	case !moved:
		return ""
	case turn.place == "":
		return "\nThis chat does not work in a folder now. Call " + workTool + " before you change files or run commands.\n"
	}
	return fmt.Sprintf("\nThis chat works in %q now.\n", e.Projects.DisplayPath(turn.place))
}

// LeaveFolder ends a chat's work in a folder it picked up. The next time, the
// model has to ask again.
func (e *Engine) LeaveFolder(ctx context.Context, session string) error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	c, err := e.chat(ctx, session)
	if err != nil {
		return err
	}
	if e.SessionBusy(c.ID) {
		return ErrBusy
	}
	return e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		dropPlace(c, c.Place)
		return nil
	})
}

func dropPlace(c *chats.Chat, place string) {
	places := map[string]chats.Access{}
	for name, a := range c.Places {
		if name != place {
			places[name] = a
		}
	}
	if c.Places = places; c.Place == place {
		c.Place = ""
	}
}

// forgetUnlinked takes folders that are no longer linked away from every chat,
// so that linking something else under the same name asks again.
func (e *Engine) forgetUnlinked(ctx context.Context) {
	list, err := e.Chats.List(ctx, false)
	if err != nil {
		return
	}
	for _, c := range list {
		var gone []string
		for place := range c.Places {
			if _, err := e.FolderPath(place, true); err != nil {
				gone = append(gone, place)
			}
		}
		if len(gone) > 0 {
			_ = e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
				for _, place := range gone {
					dropPlace(c, place)
				}
				return nil
			})
		}
	}
}
