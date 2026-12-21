package main

import (
	"os"
	"strings"
	"testing"
)

// The ✦ button's menu: every preset (✓ on the one in use), then all models.
// Chad adds its own on/off toggle last, so ours is left out.
func TestInlineMenuTicksTheModelInUse(t *testing.T) {
	items := modelMenuItems("mistralai/codestral-2508")
	for i, preset := range presetModels {
		item := items[i]
		assertEqual(t, item["title"].(string), preset.name)
		assertEqual(t, item["command"].(string), presetCommandID(preset.id))
		assertEqual(t, item["checked"].(bool), preset.id == "mistralai/codestral-2508")
	}
	commands := menuCommands(items)
	if !strings.Contains(commands, "openrouter-ghost.pick_model") {
		t.Error("the menu should offer all OpenRouter models")
	}
	if strings.Contains(commands, "openrouter-ghost.toggle_suggestions") {
		t.Error("the ✦ menu already has Chad's on/off toggle")
	}
}

// A model that isn't a preset is shown ticked, opening the full picker.
func TestMenuShowsACustomModelInUse(t *testing.T) {
	items := modelMenuItems("openai/gpt-4o:free")
	for _, item := range items[:len(presetModels)] {
		assertEqual(t, item["checked"].(bool), false)
	}
	custom := items[len(presetModels)]
	assertEqual(t, custom["title"].(string), "gpt-4o:free")
	assertEqual(t, custom["command"].(string), "openrouter-ghost.pick_model")
	assertEqual(t, custom["checked"].(bool), true)
}

// One button, one menu: only ✦ gets it; the model name item is just text.
func TestModelMenuGoesOnlyOnTheInlineButton(t *testing.T) {
	message := modelMenuMessage("mistralai/codestral-2508")
	assertEqual(t, message["method"].(string), "menus/set")
	params := message["params"].(map[string]any)
	assertEqual(t, params["place"].(string), "inline")
	if _, hasItem := params["item"]; hasItem {
		t.Error("the inline menu belongs to no status item")
	}
}

// Every command a menu entry runs must be declared: Chad drops the others.
func TestManifestDeclaresEveryMenuCommand(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range modelMenuItems("x/y") {
		command, _ := item["command"].(string)
		if command != "" && !strings.Contains(string(manifest), `id = "`+command+`"`) {
			t.Errorf("plugin.toml should declare the command %s", command)
		}
	}
}

// Chad 0.8.84 checks permissions: state/get, state/set and secrets/* need them listed.
func TestManifestListsCheckedPermissions(t *testing.T) {
	manifest, err := os.ReadFile("../plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	for _, want := range []string{`min_chad = "0.8.84"`, `permissions = ["network", "secrets", "state"]`, `untrusted = "limited"`} {
		if !strings.Contains(text, want) {
			t.Errorf("plugin.toml should say %s", want)
		}
	}
}

func menuCommands(items []map[string]any) string {
	var commands []string
	for _, item := range items {
		if command, ok := item["command"].(string); ok {
			commands = append(commands, command)
		}
	}
	return strings.Join(commands, " ")
}
