package agents

import "time"

// Codex and Antigravity read when to ask only at the start of a turn. If the
// user changes that while they work, Breeze stops the turn at a safe point and
// goes on in the same session. The user sees one reply.

// settle is how long an agent needs to keep the result of a step. If it is
// stopped sooner, it repeats the step.
const settle = time.Second / 2

const goOn = "The user changed which of your steps need their approval. Breeze asks them for you, so do not wait or ask about it. Carry on where you stopped. Do not repeat a step that finished, and run one again if it was stopped."

type rules struct {
	t Turn
	// auto is what the agent works under now.
	auto     bool
	stopping bool
	// idle is when its last step ended.
	idle time.Time
}

// loosened reports whether the agent still asks about what the user no longer
// wants to be asked about.
func (r *rules) loosened() bool { return !r.stopping && !r.auto && r.t.Auto() }

func (r *rules) tightened(busy bool) bool { return !r.stopping && r.auto && !busy && !r.t.Auto() }

// stop reports whether to stop the agent now, so that it starts to ask.
func (r *rules) stop(busy bool) bool { return r.tightened(busy) && time.Since(r.idle) >= settle }

// wake signals when stop needs another look.
func (r *rules) wake(busy bool) <-chan struct{} {
	if !r.tightened(busy) {
		return r.t.More
	}
	c := make(chan struct{})
	time.AfterFunc(time.Until(r.idle.Add(settle)), func() { close(c) })
	return c
}

// again starts over with what the user wants now.
func (r *rules) again() { r.auto, r.stopping = r.t.Auto(), false }
