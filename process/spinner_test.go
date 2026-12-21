package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func spinnerShows(out *bytes.Buffer) bool { return strings.Contains(out.String(), `"spinner":true`) }

// A fast answer leaves the status bar still: no spinner flashing on every pause.
func TestNoSpinnerForAFastAnswer(t *testing.T) {
	out := &bytes.Buffer{}
	a := &app{out: out}
	a.changeInFlight(1)
	a.changeInFlight(-1)
	time.Sleep(spinnerDelay + 100*time.Millisecond)
	if spinnerShows(out) {
		t.Error("a fast answer should not show the spinner")
	}
}

func TestSpinnerForASlowAnswer(t *testing.T) {
	out := &bytes.Buffer{}
	a := &app{out: out}
	a.changeInFlight(1)
	time.Sleep(spinnerDelay + 100*time.Millisecond)
	a.outMu.Lock()
	shown := spinnerShows(out)
	a.outMu.Unlock()
	if !shown {
		t.Error("a slow answer should show the spinner")
	}
	a.changeInFlight(-1)
	a.outMu.Lock()
	defer a.outMu.Unlock()
	last := out.String()[strings.LastIndex(out.String(), "ui/status"):]
	if !strings.Contains(last, `"spinner":false`) {
		t.Error("the spinner should stop when the answer comes")
	}
}
