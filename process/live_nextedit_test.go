//go:build live

package main

// Live quality check of next edits (costs less than a cent):
//   OPENROUTER_API_KEY=... go test -tags live -run TestLiveNextEdit -v .

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

var liveNextEdits = []struct {
	name, path, lang, before, after string
	cursorLine                      int
	want                            []string // the file after accepting everything has these
	none                            bool     // nothing else must change
}{
	{name: "renamed parameter", path: "/p/a.go", lang: "go",
		before: "func load(n int) {\n\tprint(n)\n\n\tfor i := range n {\n\t\tuse(i)\n\t}\n}\n",
		after:  "func load(count int) {\n\tprint(n)\n\n\tfor i := range n {\n\t\tuse(i)\n\t}\n}\n",
		want:   []string{"print(count)", "range count {"}},
	{name: "new argument", path: "/p/a.py", lang: "python",
		before: "def greet(name):\n    print('hi ' + name)\n\n\ngreet('Ann')\ngreet('Bob')\n",
		after:  "def greet(name, greeting):\n    print(greeting + ' ' + name)\n\n\ngreet('Ann')\ngreet('Bob')\n",
		want:   []string{"greet('Ann', ", "greet('Bob', "}, cursorLine: 1},
	{name: "renamed field", path: "/p/tree.ts", lang: "typescript",
		before: "class Node {\n  root = null;\n\n  isEmpty() {\n    return this.root === null;\n  }\n\n  clear() {\n    this.root = null;\n  }\n}\n",
		after:  "class Node {\n  top = null;\n\n  isEmpty() {\n    return this.root === null;\n  }\n\n  clear() {\n    this.root = null;\n  }\n}\n",
		want:   []string{"this.top === null", "this.top = null"}, cursorLine: 1},
	{name: "nothing to do", path: "/p/b.py", lang: "python",
		before: "def add(a, b):\n    return a + b\n\n\nprint(add(1, 2))\n",
		after:  "def add(a, b):\n    total = a + b\n    return total\n\n\nprint(add(1, 2))\n",
		none:   true, cursorLine: 1},
	{name: "nothing to do, a new comment", path: "/p/c.js", lang: "javascript",
		before: "function double(x) {\n  return x * 2;\n}\n\nconsole.log(double(4));\n",
		after:  "// Twice as much.\nfunction double(x) {\n  return x * 2;\n}\n\nconsole.log(double(4));\n",
		none:   true},
}

func TestLiveNextEdit(t *testing.T) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Skip("no OPENROUTER_API_KEY")
	}
	model := os.Getenv("MODEL")
	if model == "" {
		model = defaultModel
	}
	defaultOpenRouter.warm()
	const rounds = 3
	right, total := 0, 0
	for _, c := range liveNextEdits {
		change, _ := diffLines(c.before, c.after)
		ask := nextEditAsk{model: model, languageID: c.lang, path: c.path, text: c.after, cursorLine: c.cursorLine, linesAround: 80, recent: []lineChange{change}}
		for range rounds {
			total++
			started := time.Now()
			reply, err := defaultOpenRouter.complete(context.Background(), key, model, nextEditMessages(ask), nextEditMaxTokens, nil)
			if err != nil {
				t.Logf("%s: %v", c.name, err)
				continue
			}
			edits := parseNextEdits(reply, ask)
			result := applyEdits(c.after, edits)
			good := !c.none || len(edits) == 0
			for _, want := range c.want {
				good = good && strings.Contains(result, want)
			}
			if good {
				right++
			}
			t.Logf("%s: good=%v %dms, %d edits, reply %q", c.name, good, time.Since(started).Milliseconds(), len(edits), reply)
		}
	}
	t.Logf("RIGHT %s: %d of %d", model, right, total)
}
