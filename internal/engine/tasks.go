package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

// A background task is a chat like any other. Another chat starts it with a
// brief, it works with any model under its folder's permissions, and its
// answer is reported back. The user can open it, watch, reply or stop it.

const (
	taskTool = "start_task"
	// maxTasks is how many tasks may run at once.
	maxTasks = 4
	// taskMark starts a brief, because the user did not write it.
	taskMark = "[Brief from another chat]\n"
	// maxReport is how much of a task's answer the chat that started it gets.
	maxReport = 12 << 10
)

const taskPrompt = `
start_task gives a longer piece of work to another chat that runs in the background, such as substantial research, or one of several independent parts. Work the user wants done now, also in a linked folder, belongs in this chat. Write a complete brief, because it sees nothing of this conversation: the goal, what matters, constraints and what to report. Leave out secrets and anything it does not need. Its report arrives here by itself. Say briefly what you started and do not do the same work here. A started task is not a finished one. To act on the result without waiting for the user, also call follow_up, and you wake when the report arrives. Answer short questions and quick lookups here.
`

var taskReceipt = regexp.MustCompile(`^Started task (chat-[A-Za-z0-9_-]+)\.`)

// startedTask returns the chat a start_task call created.
func startedTask(tool, output string) string {
	if tool == taskTool {
		if m := taskReceipt.FindStringSubmatch(output); m != nil {
			return m[1]
		}
	}
	return ""
}

func (e *Engine) taskBinding(session string, cfg config.Settings) luft.ToolBinding {
	type input struct {
		Title  string `json:"title"`
		Brief  string `json:"brief"`
		Folder string `json:"folder"`
		Model  string `json:"model"`
		Copy   bool   `json:"copy"`
	}
	fields := []luft.Property{
		luft.String("title", "A few words the user will recognize", luft.Required()),
		luft.String("brief", "Everything the task needs to know, and what to report back", luft.Required()),
	}
	places := e.linkedFolders()
	if len(places) > 0 {
		keys := make([]any, len(places))
		for i, f := range places {
			keys[i] = f.key
		}
		fields = append(fields, luft.String("folder", "The linked folder to work in. Leave out for the one this chat works in, if any.", luft.Enum(keys...)))
		fields = append(fields, luft.Boolean("copy", "Work in a separate copy of the project (Git only). Use it whenever two tasks may change the same project at once, or when this chat goes on changing it. The user reviews the result and brings it into the project."))
	}
	var others []any
	for _, a := range agents.Installed() {
		if cfg.Agents[string(a.Kind)].On && a.Kind != cfg.Provider {
			others = append(others, string(a.Kind))
		}
	}
	if len(others) > 0 {
		fields = append(fields, luft.String("model", "Another agent to use, if the user asked for it or it suits the work better. Leave out to use the same model as this chat.", luft.Enum(others...)))
	}
	t, fn := luft.NewTypedTool(taskTool, "Start a background task in its own chat. It reports here when it is done.", luft.Object(fields...),
		func(ctx context.Context, in input) (string, error) {
			title, brief := oneLine(in.Title, 64), strings.TrimSpace(in.Brief)
			if title == "" || brief == "" {
				return "", errors.New("give the task a title and a brief")
			}
			where := cmp.Or(e.place(session), e.scope(session))
			if in.Folder != "" {
				at := slices.IndexFunc(places, func(f linkedFolder) bool { return f.key == in.Folder })
				if at < 0 {
					return "", errors.New("choose one of the linked folders")
				}
				where = places[at].folder
			}
			model := e.resolved(cfg)
			if in.Model != "" {
				kind := config.ProviderKind(in.Model)
				if _, err := e.agentFor(kind); err != nil {
					return "", err
				}
				model = cliChoice(cfg, kind)
			}
			id, err := e.startTask(ctx, session, where, title, brief, model, in.Copy)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Started task %s. It works in its own chat, which the user can open. Its report will appear here.", id), nil
		})
	return luft.ToolBinding{Tool: t, Func: fn, Meta: luft.ToolMetadata{Source: "tasks"}}
}

func (e *Engine) startTask(ctx context.Context, parent, folder, title, brief string, model ModelChoice, copied bool) (string, error) {
	from, err := e.chat(ctx, parent)
	if err != nil {
		return "", err
	}
	if from.Task != nil {
		return "", errors.New("a background task cannot start another one. Do the work here")
	}
	e.mu.Lock()
	if e.tasks >= maxTasks {
		e.mu.Unlock()
		return "", fmt.Errorf("%d tasks are already running. Wait for one to finish", maxTasks)
	}
	e.tasks++
	e.mu.Unlock()
	started := false
	defer func() {
		if !started {
			e.mu.Lock()
			e.tasks--
			e.mu.Unlock()
		}
	}()
	if err := e.claim(ctx, parent); err != nil {
		return "", err
	}
	c, err := e.CreateInFolder(ctx, folder, title)
	if err != nil {
		return "", err
	}
	if err := e.changeChat(ctx, c.ID, func(c *chats.Chat) error {
		c.Task, c.Model, c.Effort = &chats.Task{Parent: from.ID, Running: true}, model, from.Effort
		// In a folder where this chat may work, it asks when this chat does.
		// Another one has its own setting.
		if _, ok := from.Places[folder]; ok || from.Folder == folder {
			c.Auto = accessIn(from, folder).Auto
		}
		return nil
	}); err != nil {
		return "", err
	}
	if copied {
		if err := e.makeCopy(ctx, c.ID, folder); err != nil {
			_ = e.Chats.Delete(context.WithoutCancel(ctx), c.ID, false)
			e.Changed()
			return "", err
		}
	}
	started = true
	e.following.Go(func() {
		defer func() {
			e.mu.Lock()
			e.tasks--
			e.mu.Unlock()
		}()
		ctx := e.context()
		reply, err := e.sendMessage(ctx, ChatRequest{SessionID: c.ID, Text: taskMark + brief, task: true}, nil)
		if ctx.Err() != nil {
			return // Breeze is closing. The next start reports it.
		}
		e.taskDone(c.ID, reply.Body, err)
	})
	return c.ID, nil
}

// taskDone reports a task's answer to the chat that started it.
func (e *Engine) taskDone(id, answer string, failed error) {
	ctx := context.Background()
	var parent, title string
	if err := e.Chats.Update(ctx, id, func(c *chats.Chat) error {
		if c.Task == nil || !c.Task.Running {
			return ErrSession
		}
		c.Task.Running = false
		parent, title = c.Task.Parent, c.Name()
		return nil
	}); err != nil {
		return
	}
	outcome := "finished"
	canceled := errors.Is(failed, context.Canceled)
	switch {
	case canceled:
		outcome, answer = "stopped", "It was stopped before it finished. Open it to continue."
	case failed != nil:
		outcome, answer = "ran into a problem", modelProblem(failed)
	}
	answer = clip(cmp.Or(strings.TrimSpace(answer), "It ended without an answer. Open it to see what it did."), maxReport) + e.copyReport(ctx, id)
	heading := strings.NewReplacer("[", "(", "]", ")").Replace(title) + " " + outcome
	report := luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: jobReportMark + heading + ", " + id + "]\n\n" + answer}}}
	if err := e.appendToChat(ctx, parent, report); err != nil {
		log.Printf("breezed: could not report a finished task: %v", err)
		if !canceled {
			e.tell(id, answer)
		}
		return
	}
	waiting := false
	_ = e.changeFollow(parent, func(f *chats.Follow) {
		if waiting = !f.Paused; waiting {
			f.Next = time.Now().UTC()
		}
	})
	if canceled {
		e.Changed()
	} else if !waiting {
		e.tell(parent, heading+"\n"+answer)
	}
}

// endLostTasks reports tasks that were running when Breeze last closed.
func (e *Engine) endLostTasks(ctx context.Context) {
	list, err := e.Chats.List(ctx, false)
	if err != nil {
		return
	}
	for _, c := range list {
		if c.Task != nil && c.Task.Running && e.turn(c.ID) == nil {
			e.taskDone(c.ID, "", errors.New("Breeze closed while it was working. Open it and send a message to continue"))
		}
	}
}
