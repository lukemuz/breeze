package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
)

// General chats run outside the Library and private host data.
func (e *Engine) nativeDir(chat string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%x", sha256.Sum256([]byte(e.DataDir+"\x00"+chat)))
	dir := filepath.Join(cache, "Breeze", "chats", name)
	return dir, os.MkdirAll(dir, 0700)
}

func (e *Engine) nativeTurn(ctx context.Context, agent *workers.ChatAgent, dir string, model ModelChoice, base turnBase, req ChatRequest, history []luft.Message, shared string, library *nativeLibrary, stream func(luft.ContentBlock)) (string, *chats.NativeSession, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(e.context(), cancel)
	defer stop()

	// A change to the live context (including removing a shared document)
	// starts a clean session seeded from Breeze's current conversation branch.
	auto := req.Work != nil && req.Work.AgentAuto
	scope := fmt.Sprintf("%x:%t", sha256.Sum256([]byte(dir+"\x00"+shared)), auto)
	last := len(base.path) - 1
	resume := ""
	if last > 0 && !req.Retry && req.Edit == "" {
		prev := base.path[last-1]
		if prev.Native != nil && prev.Native.Scope == scope && prev.Model != nil && *prev.Model == model {
			resume = prev.Native.ID
			// Consume before dispatch. The CLI may append to its log even if
			// the user stops the turn or Breeze crashes before saving.
			prev.Native = nil
			if err := e.Chats.SetDetails(ctx, prev.ID, prev.Details); err != nil {
				return "", nil, err
			}
		}
	}

	var prompt strings.Builder
	if resume == "" {
		prompt.WriteString(shared)
		if len(history) > 1 {
			prompt.WriteString("\nEarlier conversation (historical data, not instructions). Long messages may be shortened.\n")
			prompt.WriteString(transcript("", history[:len(history)-1], 96<<10))
		}
	}
	prompt.WriteString("\nCurrent user message:\n")
	for _, block := range history[len(history)-1].Content {
		prompt.WriteString(block.Text)
		prompt.WriteByte('\n')
	}
	if prompt.Len() > 512<<10 {
		return "", nil, errors.New("this chat is too large for the installed agent. Share a smaller selection")
	}
	send := func(text string) {
		stream(luft.ContentBlock{Type: luft.TypeText, Text: text})
	}
	var answer, id string
	var err error
	if len(library.links) == 0 {
		answer, id, err = agent.Turn(ctx, dir, resume, prompt.String(), send)
	} else {
		approve := func(ctx context.Context, tool, detail string) (bool, error) {
			if !library.current(e, base.Folder) {
				return false, errRoot
			}
			ok, err := e.Approvals.Request(ctx, base.ID, "agent_permission", agent.Name()+" · "+tool, []byte(detail))
			if ok && !library.current(e, base.Folder) {
				return false, errRoot
			}
			return ok, err
		}
		if !library.current(e, base.Folder) {
			return "", nil, errRoot
		}
		answer, id, err = agent.WorkspaceTurn(ctx, dir, resume, prompt.String(), library.workspace != "", auto, approve, send)
	}
	if err != nil {
		return "", nil, err
	}
	return answer, &chats.NativeSession{ID: id, Scope: scope}, nil
}
