package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type fakeDeps struct {
	key        string
	reply      string
	replyErr   error
	completes  int
	missingKey int
	badKey     int
}

func (f *fakeDeps) apiKey() string { return f.key }
func (f *fakeDeps) complete(context.Context, string, string, []message, int) (string, error) {
	f.completes++
	return f.reply, f.replyErr
}
func (f *fakeDeps) onMissingKey() { f.missingKey++ }
func (f *fakeDeps) onBadKey()     { f.badKey++ }

func newFake() *fakeDeps { return &fakeDeps{key: "sk-test", reply: "b)"} }

func testSettings() settings {
	var s settings
	json.Unmarshal([]byte(`{"model":"m/1","max_tokens":64,"lines_before":50,"lines_after":20,"automatic":true}`), &s)
	return s
}

func testParams() completionParams {
	var p completionParams
	json.Unmarshal([]byte(`{"path":"/p/a.py","languageId":"python","version":1,"text":"print(a, )\n",
		"position":{"line":0,"col":9},"context":{"triggerKind":"automatic"}}`), &p)
	return p
}

func provide(p *provider, params completionParams, s settings, deps *fakeDeps) (string, error) {
	return p.provide(context.Background(), params, s, deps)
}

func TestProvideReturnsTheCleanedSuggestion(t *testing.T) {
	text, err := provide(newProvider(), testParams(), testSettings(), newFake())
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, text, "b")
}

func TestProvideAsksTheModelOnceForTheSameSpot(t *testing.T) {
	deps, p := newFake(), newProvider()
	provide(p, testParams(), testSettings(), deps)
	newer := testParams()
	newer.Version = 2
	provide(p, newer, testSettings(), deps)
	assertEqual(t, deps.completes, 1)
}

func TestProvideReportsAMissingKey(t *testing.T) {
	deps := newFake()
	deps.key = ""
	text, _ := provide(newProvider(), testParams(), testSettings(), deps)
	assertEqual(t, text, "")
	assertEqual(t, deps.missingKey, 1)
	assertEqual(t, deps.completes, 0)
}

func TestProvideSkipsWithoutText(t *testing.T) {
	deps := newFake()
	params := testParams()
	params.Text = nil
	text, _ := provide(newProvider(), params, testSettings(), deps)
	assertEqual(t, text, "")
	assertEqual(t, deps.completes, 0)
}

func TestProvideSkipsAutomaticRequestsWhenAutomaticIsOff(t *testing.T) {
	deps, p := newFake(), newProvider()
	manual := testSettings()
	off := false
	manual.Automatic = &off
	text, _ := provide(p, testParams(), manual, deps)
	assertEqual(t, text, "")
	invoked := testParams()
	invoked.Context.TriggerKind = "invoked"
	provide(p, invoked, manual, deps)
	assertEqual(t, deps.completes, 1)
}

func TestProvideReportsARefusedKey(t *testing.T) {
	deps := newFake()
	deps.replyErr = &completeError{message: "OpenRouter 401: bad", badKey: true}
	text, err := provide(newProvider(), testParams(), testSettings(), deps)
	assertEqual(t, text, "")
	assertEqual(t, err, nil)
	assertEqual(t, deps.badKey, 1)
}

func TestProvidePassesOtherErrorsOnForTheLog(t *testing.T) {
	deps := newFake()
	deps.replyErr = errors.New("OpenRouter 429: slow down")
	_, err := provide(newProvider(), testParams(), testSettings(), deps)
	if err == nil || err.Error() != "OpenRouter 429: slow down" {
		t.Fatalf("got %v", err)
	}
}

func TestProvideDoesNotCacheAnEmptyAnswer(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.reply = ""
	provide(p, testParams(), testSettings(), deps)
	provide(p, testParams(), testSettings(), deps)
	assertEqual(t, deps.completes, 2)
}

func TestProvideNeverSendsSecretFiles(t *testing.T) {
	deps := newFake()
	params := testParams()
	params.Path = "/p/.env"
	secret := "API_KEY=sk-live-"
	params.Text = &secret
	text, _ := provide(newProvider(), params, testSettings(), deps)
	assertEqual(t, text, "")
	assertEqual(t, deps.completes, 0)
}

func TestModelFromSettings(t *testing.T) {
	cases := []struct{ json, want string }{
		{`{"model":"mistralai/codestral-2508"}`, "mistralai/codestral-2508"},
		{`{"model":"custom","custom_model":"  anthropic/claude-haiku-5.5 "}`, "anthropic/claude-haiku-5.5"},
		{`{}`, defaultModel},
		{`{"model":"custom","custom_model":"  "}`, defaultModel},
	}
	for _, c := range cases {
		var s settings
		json.Unmarshal([]byte(c.json), &s)
		assertEqual(t, s.model(), c.want)
	}
}
