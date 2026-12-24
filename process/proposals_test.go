package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeChad reads what the program sends and answers edits/propose.
type fakeChad struct {
	mu       sync.Mutex
	app      *app
	reason   string // when set, proposals are refused with it
	proposed []proposal
	withdraw int
}

func (c *fakeChad) Write(framed []byte) (int, error) {
	body, err := readMessage(bufio.NewReader(bytes.NewReader(framed)))
	if err != nil {
		return 0, err
	}
	var sent struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	json.Unmarshal(body, &sent)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch sent.Method {
	case "edits/propose":
		var p proposal
		json.Unmarshal(sent.Params, &p)
		c.proposed = append(c.proposed, p)
		answer, _ := json.Marshal(map[string]any{"shown": c.reason == "", "reason": c.reason})
		go c.app.onResponse(incoming{ID: sent.ID, Result: answer})
	case "edits/withdraw":
		c.withdraw++
	}
	return len(framed), nil
}

func (c *fakeChad) proposals() []proposal {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]proposal(nil), c.proposed...)
}

func nextEditSetup(reply string) (*nextEditor, *fakeChad, *fakeDeps) {
	chad := &fakeChad{}
	a := &app{out: chad}
	chad.app = a
	deps := newFake()
	deps.reply = reply
	n := newNextEditor(a)
	n.pause = 5 * time.Millisecond
	return n, chad, deps
}

func paramsFor(text string, version, line int) completionParams {
	params := testParams()
	params.Path, params.Text, params.Version = "/p/a.go", &text, version
	params.Position.Line, params.Position.Col = line, 0
	return params
}

const beforeRename = "func load(n int) {\n\tprint(n)\n\tuse(n)\n}"
const afterRename = "func load(count int) {\n\tprint(n)\n\tuse(n)\n}"
const renameReply = "@@ 2\n-\tprint(n)\n+\tprint(count)\n@@ 3\n-\tuse(n)\n+\tuse(count)"

func TestAnEditGetsProposalsElsewhere(t *testing.T) {
	n, chad, deps := nextEditSetup(renameReply)
	n.textSeen(paramsFor(beforeRename, 1, 0), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 0) // nothing was edited yet
	n.textSeen(paramsFor(afterRename, 7, 0), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 1)
	got := chad.proposals()
	assertEqual(t, len(got), 2)
	assertEqual(t, got[0].Version, 7)
	assertEqual(t, got[0].Path, "/p/a.go")
	assertEqual(t, got[0].Edits[0].Text, "count")
	if got[0].ID == got[1].ID {
		t.Error("each proposal needs its own id")
	}
}

func rename(n *nextEditor, deps *fakeDeps, s settings) {
	n.textSeen(paramsFor(beforeRename, 1, 0), s, deps)
	n.textSeen(paramsFor(afterRename, 2, 0), s, deps)
	n.wait()
}

func TestNextEditsAreAskedOnlyWhenWanted(t *testing.T) {
	off := false
	turnedOff, manual := testSettings(), testSettings()
	turnedOff.NextEdit, manual.Automatic = &off, &off
	for name, s := range map[string]settings{"next_edit off": turnedOff, "automatic off": manual} {
		n, _, deps := nextEditSetup(renameReply)
		rename(n, deps, s)
		if deps.calls() != 0 {
			t.Errorf("%s: the model was asked", name)
		}
	}
	n, _, deps := nextEditSetup(renameReply)
	deps.key = ""
	rename(n, deps, testSettings())
	assertEqual(t, deps.calls(), 0)
}

func TestSecretFilesAreNeverSentForNextEdits(t *testing.T) {
	n, _, deps := nextEditSetup(renameReply)
	for i, text := range []string{"KEY=a", "KEY=b"} {
		params := paramsFor(text, i, 0)
		params.Path = "/p/.env"
		n.textSeen(params, testSettings(), deps)
	}
	n.wait()
	assertEqual(t, deps.calls(), 0)
	assertEqual(t, len(n.recent.files), 0)
}

func TestMovingTheCursorDoesNotAskAgain(t *testing.T) {
	n, _, deps := nextEditSetup(renameReply)
	rename(n, deps, testSettings())
	n.textSeen(paramsFor(afterRename, 2, 3), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 1)
}

func TestTypingOnCancelsTheOlderQuestion(t *testing.T) {
	n, chad, deps := nextEditSetup(renameReply)
	deps.gate = make(chan struct{})
	n.textSeen(paramsFor(beforeRename, 1, 0), testSettings(), deps)
	n.textSeen(paramsFor(afterRename, 2, 0), testSettings(), deps)
	waitFor(t, func() bool { return deps.calls() == 1 })
	n.textSeen(paramsFor(strings.Replace(afterRename, "count", "counts", 1), 3, 0), testSettings(), deps)
	waitFor(t, func() bool { return deps.cancelled() == 1 && deps.calls() == 2 })
	close(deps.gate)
	n.wait()
	for _, p := range chad.proposals() {
		assertEqual(t, p.Version, 3)
	}
}

func TestARejectedEditIsNotProposedAgain(t *testing.T) {
	n, chad, deps := nextEditSetup(renameReply)
	rename(n, deps, testSettings())
	n.resolved(chad.proposals()[0].ID, "rejected")
	n.textSeen(paramsFor(afterRename+"\n", 3, 0), testSettings(), deps)
	n.wait()
	got := chad.proposals()
	assertEqual(t, len(got), 3) // the two first ones, then only the other one
	assertEqual(t, got[2].Edits[0].Range.Start.Line, 2)
}

// Tab, Tab, Tab through a rename: accepting one keeps the others.
func TestAcceptingOneKeepsTheOthers(t *testing.T) {
	n, chad, deps := nextEditSetup(renameReply)
	rename(n, deps, testSettings())
	n.resolved(chad.proposals()[0].ID, "accepted")
	accepted := strings.Replace(afterRename, "print(n)", "print(count)", 1)
	n.textSeen(paramsFor(accepted, 3, 1), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 1)
	assertEqual(t, chad.withdraw, 0)
	// The next real edit asks again, and the new answer replaces what's left.
	n.textSeen(paramsFor(accepted+"\n", 4, 1), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 2)
	assertEqual(t, chad.withdraw, 1)
}

func TestProposalsTurnedOffInChadStopTheQuestions(t *testing.T) {
	n, chad, deps := nextEditSetup(renameReply)
	chad.reason = "off"
	rename(n, deps, testSettings())
	assertEqual(t, len(chad.proposals()), 1)
	n.textSeen(paramsFor(afterRename+"\n", 3, 0), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 1)
	n.settingsChanged()
	n.textSeen(paramsFor(afterRename+"\n\n", 4, 0), testSettings(), deps)
	n.wait()
	assertEqual(t, deps.calls(), 2)
}

func TestInlineCompletionDrivesNextEdits(t *testing.T) {
	chad := &fakeChad{}
	a := &app{out: chad, provider: newProvider(), keyLoaded: true}
	chad.app = a
	a.nextEdits = newNextEditor(a)
	raw, _ := json.Marshal(map[string]any{"path": "/p/a.go", "version": 1, "text": beforeRename, "position": map[string]int{"line": 0, "col": 0}})
	a.handle(incoming{ID: json.RawMessage("1"), Method: "provide/inlineCompletion", Params: raw})
	assertEqual(t, len(a.nextEdits.recent.files), 1)
}
