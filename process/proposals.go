package main

// Next edits, the Chad part: after an edit, ask in the background what else
// must change and propose it (edits/propose). Chad shows the hint, jumps there
// on Tab and accepts on the next Tab. Ghost text never waits for any of this.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// nextEditPause: how long the text must stay the same (after Chad's own pause)
// before the model is asked.
const nextEditPause = 250 * time.Millisecond

// keepRejected bounds the edits remembered as unwanted.
const keepRejected = 200

type proposal struct {
	ID      string     `json:"id"`
	Path    string     `json:"path"`
	Version int        `json:"version"`
	Label   string     `json:"label"`
	Edits   []textEdit `json:"edits"`
}

type nextEditor struct {
	app    *app
	recent *recentEdits // reader goroutine only
	pause  time.Duration

	jobs sync.WaitGroup

	mu       sync.Mutex
	cancel   context.CancelFunc  // the question being asked
	live     map[string]string   // shown proposals: id -> what they change
	rejected map[string]struct{} // what the user said no to
	nextID   int
	accepted bool // the next text change is an accepted proposal
	off      bool // the user turned proposals off in Chad
}

func newNextEditor(a *app) *nextEditor {
	return &nextEditor{
		app: a, recent: newRecentEdits(), pause: nextEditPause,
		live: map[string]string{}, rejected: map[string]struct{}{},
	}
}

// textSeen follows the text (every request carries it) and asks for next edits
// when it changed. Call it from the reader goroutine: texts must come in order.
func (n *nextEditor) textSeen(params completionParams, s settings, d deps) {
	wanted := s.NextEdit == nil || *s.NextEdit
	if !wanted || params.Text == nil || len(*params.Text) > maxFileBytes || isSensitivePath(params.Path) {
		return
	}
	if !n.recent.see(params.Path, *params.Text) {
		return
	}
	ctx, ask := n.startQuestion()
	recent := n.recent.of(params.Path)
	automatic := s.Automatic == nil || *s.Automatic
	if !ask || len(recent) == 0 || !(automatic || params.Context.TriggerKind == "invoked") {
		return
	}
	question := nextEditAsk{
		model: s.model(), languageID: params.LanguageID, path: params.Path, text: *params.Text,
		cursorLine: params.Position.Line, linesAround: orDefault(s.LinesBefore, 80), recent: recent,
	}
	n.jobs.Add(1)
	go func() {
		defer n.jobs.Done()
		if err := n.askAndPropose(ctx, question, params.Version, d); err != nil && ctx.Err() == nil {
			logf("next edit: %v", err)
		}
	}()
}

// startQuestion cancels the older question (it was about an older text) and
// says whether to ask a new one: not right after an accept while other
// proposals of the same answer still wait for their Tab.
func (n *nextEditor) startQuestion() (context.Context, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.cancel != nil {
		n.cancel()
	}
	wasAccept := n.accepted
	n.accepted = false
	if n.off || (wasAccept && len(n.live) > 0) {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.cancel = cancel
	return ctx, true
}

func (n *nextEditor) askAndPropose(ctx context.Context, ask nextEditAsk, version int, d deps) error {
	select {
	case <-time.After(n.pause):
	case <-ctx.Done():
		return nil
	}
	key := d.apiKey()
	if key == "" {
		return nil // the ghost text request already says so
	}
	reply, err := d.complete(ctx, key, ask.model, nextEditMessages(ask), nextEditMaxTokens, nil)
	var failure *completeError
	if errors.As(err, &failure) && failure.badKey {
		d.onBadKey()
		return nil
	}
	if err != nil {
		return err
	}
	return n.propose(ctx, ask, version, parseNextEdits(reply, ask))
}

// propose replaces the proposals shown with these.
func (n *nextEditor) propose(ctx context.Context, ask nextEditAsk, version int, edits []textEdit) error {
	proposals := n.replaceLive(ctx, ask, version, edits)
	if len(proposals) > 0 {
		logf("next edit: %d proposed", len(proposals))
	}
	for _, p := range proposals {
		raw, err := n.app.request("edits/propose", p)
		if err != nil {
			n.forget(p.ID)
			return err
		}
		var answer struct {
			Shown  bool   `json:"shown"`
			Queued bool   `json:"queued"`
			Reason string `json:"reason"`
		}
		json.Unmarshal(raw, &answer)
		if answer.Shown || answer.Queued {
			continue
		}
		n.forget(p.ID)
		logf("next edit not shown: %s", answer.Reason)
		if answer.Reason == "off" {
			n.mu.Lock()
			n.off = true
			n.mu.Unlock()
			return nil
		}
	}
	return nil
}

// replaceLive withdraws what's shown and registers the new proposals, leaving
// out what the user rejected before. Nothing happens when ctx was cancelled.
func (n *nextEditor) replaceLive(ctx context.Context, ask nextEditAsk, version int, edits []textEdit) []proposal {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	if len(n.live) > 0 {
		clear(n.live)
		n.app.send(map[string]any{"method": "edits/withdraw", "params": map[string]any{"all": true}})
	}
	var proposals []proposal
	for _, edit := range edits {
		what := describeEdit(ask, edit)
		if _, unwanted := n.rejected[what]; unwanted {
			continue
		}
		n.nextID++
		id := fmt.Sprintf("next-edit-%d", n.nextID)
		n.live[id] = what
		proposals = append(proposals, proposal{ID: id, Path: ask.path, Version: version, Label: "Next edit", Edits: []textEdit{edit}})
	}
	return proposals
}

// describeEdit names an edit by its file, the lines it's on and its new text,
// so it's recognized when it moved.
func describeEdit(ask nextEditAsk, edit textEdit) string {
	lines := splitLines(ask.text, edit.Range.Start.Line, edit.Range.End.Line)
	described, _ := json.Marshal([]any{ask.path, lines, edit.Range.Start.Col, edit.Text})
	return string(described)
}

func (n *nextEditor) forget(id string) {
	n.mu.Lock()
	delete(n.live, id)
	n.mu.Unlock()
}

// resolved: the user accepted or rejected a proposal, or it went away.
func (n *nextEditor) resolved(id, outcome string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	what, ours := n.live[id]
	if !ours || outcome == "partial" { // part of it went in, the rest still shows
		return
	}
	delete(n.live, id)
	switch outcome {
	case "accepted":
		n.accepted = true
	case "rejected":
		if len(n.rejected) >= keepRejected {
			clear(n.rejected)
		}
		n.rejected[what] = struct{}{}
	}
}

// settingsChanged: proposals may be on again.
func (n *nextEditor) settingsChanged() {
	n.mu.Lock()
	n.off = false
	n.mu.Unlock()
}

// wait is for tests: the questions asked so far are done.
func (n *nextEditor) wait() { n.jobs.Wait() }
