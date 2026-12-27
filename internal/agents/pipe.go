package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"sync"
)

type object = map[string]any

// pipe exchanges one JSON object per line with a running agent.
type pipe struct {
	ctx  context.Context
	stop context.CancelCauseFunc
	cmd  *exec.Cmd
	in   *json.Encoder
	out  *bufio.Scanner
	done func()
}

// notice watches an agent's diagnostics for a sign-in it cannot finish here.
// They are never shown, because they can hold links and account details.
type notice struct {
	stop context.CancelCauseFunc
	err  error
}

func (n notice) Write(b []byte) (int, error) {
	if bytes.Contains(bytes.ToLower(b), []byte("authentication required")) {
		n.stop(n.err)
	}
	return len(b), nil
}

func (a Agent) open(ctx context.Context, dir string, env []string, args ...string) (*pipe, error) {
	ctx, stop := context.WithCancelCause(ctx)
	cmd := a.command(ctx, dir, args...)
	cmd.Env = append(cmd.Env, env...)
	cmd.Stderr = notice{stop, a.signIn()}
	in, err := cmd.StdinPipe()
	if err != nil {
		stop(nil)
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		stop(nil)
		return nil, errors.New("could not start " + a.Name)
	}
	unblock := context.AfterFunc(ctx, func() { _ = out.Close() })
	p := &pipe{ctx: ctx, stop: stop, cmd: cmd, in: json.NewEncoder(in), out: bufio.NewScanner(out)}
	p.out.Buffer(nil, 32<<20) // One line can hold a whole file or image.
	p.done = sync.OnceFunc(func() {
		_ = in.Close()
		unblock()
		stop(nil)
		_ = cmd.Wait()
	})
	return p, nil
}

// next reads the following object and skips anything else.
func (p *pipe) next(v any) error {
	for p.out.Scan() {
		if line := p.out.Bytes(); len(line) > 0 && line[0] == '{' && json.Unmarshal(line, v) == nil {
			return nil
		}
	}
	return p.failure()
}

func (p *pipe) send(v any) error {
	if p.ctx.Err() != nil || p.in.Encode(v) != nil {
		return p.failure()
	}
	return nil
}

func (p *pipe) failure() error {
	if err := context.Cause(p.ctx); err != nil {
		return err
	}
	return errProtocol
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
