package main

import (
	"context"
	"testing"
	"time"
)

// Typing what a suggestion says uses the rest of it: no new request.
func TestTypedThroughKeepsTheRestOfTheSuggestion(t *testing.T) {
	rest, ok := typedThrough("x = fo", "o(bar)", "x = foo(")
	assertEqual(t, ok, true)
	assertEqual(t, rest, "bar)")
}

func TestTypedThroughNeedsTheSameStartAndMatchingText(t *testing.T) {
	cases := []struct{ oldPrefix, suggestion, newPrefix string }{
		{"x = fo", "o(bar)", "x = fox"},      // typed something else
		{"x = fo", "o(bar)", "x = f"},        // went back
		{"x = fo", "o(bar)", "y = foo"},      // a different spot
		{"x = fo", "o(bar)", "x = foo(bar)"}, // typed all of it: nothing left to show
		{"x = fo", "o(bar)", "x = fo"},       // same spot: the exact cache answers that
	}
	for _, c := range cases {
		if rest, ok := typedThrough(c.oldPrefix, c.suggestion, c.newPrefix); ok {
			t.Errorf("%q + %q at %q: want no reuse, got %q", c.oldPrefix, c.suggestion, c.newPrefix, rest)
		}
	}
}

func TestTypedThroughAcrossANewline(t *testing.T) {
	rest, ok := typedThrough("if x:", "\n    return 1\n    pass", "if x:\n    ret")
	assertEqual(t, ok, true)
	assertEqual(t, rest, "urn 1\n    pass")
}

// Streaming stops once the reply has closed the cursor's block: the rest is cut anyway.
func TestEnoughOnceTheBlockIsClosed(t *testing.T) {
	prefix := "def f(x):\n    if x:\n        "
	assertEqual(t, enough("return 1\n", prefix), false)
	assertEqual(t, enough("return 1\n    else:", prefix), false) // that line isn't finished yet
	assertEqual(t, enough("return 1\n    else:\n", prefix), true)
}

// An echo of the lines before the cursor sits at lower indentation: not the block's end.
func TestNotEnoughWhileTheModelEchoesThePrefix(t *testing.T) {
	prefix := "def f(x):\n    if x:\n        ret"
	assertEqual(t, enough("def f(x):\n    if x:\n", prefix), false)
	assertEqual(t, enough("    if x:\n        return x\n", prefix), false)
	assertEqual(t, enough("        return x\n    print(x)\n", prefix), true)
}

func TestNotEnoughBeforeAFullLine(t *testing.T) {
	assertEqual(t, enough("", "x = "), false)
	assertEqual(t, enough("foo(", "x = "), false)
}

func paramsAt(text string, col int) completionParams {
	p := testParams()
	p.Text, p.Position.Line, p.Position.Col = &text, 0, col
	return p
}

// Typed what the suggestion said: its rest comes from memory, no new request.
func TestProvideReusesASuggestionTypedThrough(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.reply = "o(bar)"
	first, _ := provide(p, paramsAt("x = fo\n", 6), testSettings(), deps)
	assertEqual(t, first, "o(bar)")
	next, _ := provide(p, paramsAt("x = foo(\n", 8), testSettings(), deps)
	assertEqual(t, next, "bar)")
	assertEqual(t, deps.calls(), 1)
}

// Chad cancels the request when a key is typed; the call keeps going for a
// moment, and the next request (typed through) gets its answer.
func TestACancelledCallIsJoinedByTheNextKeystroke(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.reply, deps.gate = "o(bar)", make(chan struct{})
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	go p.provide(firstCtx, paramsAt("x = fo\n", 6), testSettings(), deps)
	waitFor(t, func() bool { return deps.calls() == 1 })
	cancelFirst()

	got := make(chan string)
	go func() {
		text, _ := provide(p, paramsAt("x = foo\n", 7), testSettings(), deps)
		got <- text
	}()
	time.Sleep(50 * time.Millisecond)
	close(deps.gate)
	assertEqual(t, <-got, "(bar)")
	assertEqual(t, deps.calls(), 1)
}

// Nobody waiting any more: the call is cancelled after the grace period.
func TestAnAbandonedCallStopsAfterTheGrace(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.gate = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	go p.provide(ctx, paramsAt("x = fo\n", 6), testSettings(), deps)
	waitFor(t, func() bool { return deps.calls() == 1 })
	cancel()
	waitFor(t, func() bool { return deps.cancelled() == 1 })
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
