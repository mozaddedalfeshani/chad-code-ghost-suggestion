package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAfterAcceptingPutsTheSuggestionAtTheCursor(t *testing.T) {
	text, line, col := afterAccepting("print(a, )\n", 0, 9, "b")
	assertEqual(t, text, "print(a, b)\n")
	assertEqual(t, line, 0)
	assertEqual(t, col, 10)

	text, line, col = afterAccepting("def f():\n\nx = 1", 1, 0, "    return 1\n    pass")
	assertEqual(t, text, "def f():\n    return 1\n    pass\nx = 1")
	assertEqual(t, line, 2)
	assertEqual(t, col, 8)

	text, _, col = afterAccepting("é = ", 0, 4, "ü")
	assertEqual(t, text, "é = ü")
	assertEqual(t, col, 5)
}

func prefetchSettings() settings {
	s := testSettings()
	on := true
	s.Prefetch = &on
	return s
}

// A shown suggestion starts a background request for the spot after it, so
// the next one is ready when Chad asks right after Tab.
func TestTheNextSuggestionIsPreloaded(t *testing.T) {
	deps, p := newFake(), newProvider()
	first, _ := provide(p, testParams(), prefetchSettings(), deps)
	assertEqual(t, first, "b")
	p.waitForPreload()
	assertEqual(t, deps.calls(), 2)
	if !strings.Contains(deps.prompts[1], "print(a, b"+cursorMarker+")") {
		t.Errorf("the preload should ask with the suggestion accepted, got %q", deps.prompts[1])
	}

	accepted := testParams()
	text := "print(a, b)\n"
	accepted.Text, accepted.Position.Col, accepted.Version = &text, 10, 2
	provide(p, accepted, prefetchSettings(), deps)
	p.waitForPreload()
	// Served from the preload; its own preload asks for the spot after it.
	assertEqual(t, deps.calls(), 3)
}

func TestNothingIsPreloadedWhenTheSettingIsOff(t *testing.T) {
	deps, p := newFake(), newProvider()
	provide(p, testParams(), testSettings(), deps)
	p.waitForPreload()
	assertEqual(t, deps.calls(), 1)
}

func TestNothingIsPreloadedAfterNoSuggestion(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.reply = ""
	provide(p, testParams(), prefetchSettings(), deps)
	p.waitForPreload()
	assertEqual(t, deps.calls(), 1)
}

// Asked again for a spot whose answer is still coming: wait for it, don't ask twice.
func TestARequestJoinsTheSameCallInFlight(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.gate = make(chan struct{})
	var wg sync.WaitGroup
	results := make([]string, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], _ = provide(p, testParams(), testSettings(), deps)
		}()
	}
	for deps.calls() == 0 {
	}
	close(deps.gate)
	wg.Wait()
	assertEqual(t, deps.calls(), 1)
	assertEqual(t, results[0], "b")
	assertEqual(t, results[1], "b")
}

// A request that joined a preload which a newer preload then cancelled keeps
// that call going (it still waits for it): no empty answer, no second request.
func TestARequestOutlivesACancelledPreload(t *testing.T) {
	deps, p := newFake(), newProvider()
	deps.gate = make(chan struct{})
	here := p.spotAt("print(a, )\n", 0, 9, testParams(), testSettings())
	elsewhere := p.spotAt("x = \n", 0, 4, testParams(), testSettings())
	p.preload(here, deps)
	for deps.calls() < 1 {
	}
	result := make(chan string)
	go func() {
		suggestion, _ := p.ask(context.Background(), here, deps)
		result <- suggestion
	}()
	time.Sleep(50 * time.Millisecond)                    // it joins the preload
	p.preload(elsewhere, deps)                           // cancels the first preload
	waitFor(t, func() bool { return deps.calls() == 2 }) // here, elsewhere
	time.Sleep(grace + 100*time.Millisecond)             // past the grace: still not cancelled
	close(deps.gate)
	assertEqual(t, <-result, "b")
	p.waitForPreload()
	assertEqual(t, deps.calls(), 2)
	assertEqual(t, deps.cancelled(), 0)
}
