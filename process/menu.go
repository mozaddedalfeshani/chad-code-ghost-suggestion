package main

// The model menu: Chad 0.8.84 lets the program fill a menu at run time (menus/set).
// The same models show on the status item's menu and on Chad's ✦ button.

const (
	menuForStatus = "status"
	menuForInline = "inline" // Chad's ✦ button: Chad adds its own on/off toggle last
)

// modelMenuItems lists the presets (ticked when in use), the model in use when
// it isn't a preset, then "All OpenRouter models…" and, on the status item, on/off.
func modelMenuItems(current, place string) []map[string]any {
	items := make([]map[string]any, 0, len(presetModels)+4)
	isPreset := false
	for _, preset := range presetModels {
		inUse := preset.id == current
		isPreset = isPreset || inUse
		items = append(items, map[string]any{
			"title": preset.name, "command": presetCommandID(preset.id), "checked": inUse, "group": "1_models",
		})
	}
	if !isPreset {
		items = append(items, map[string]any{
			"title": statusText(current), "command": "openrouter-ghost.pick_model", "checked": true, "group": "1_models",
		})
	}
	items = append(items, map[string]any{"title": "All OpenRouter models…", "command": "openrouter-ghost.pick_model", "group": "2_more"})
	if place == menuForStatus {
		items = append(items, map[string]any{
			"title": "Turn inline suggestions off / on", "command": "openrouter-ghost.toggle_suggestions", "group": "3_toggle",
		})
	}
	return items
}

// modelMenuMessages are the menus/set notifications for the status item and the ✦ button.
func modelMenuMessages(current string) []map[string]any {
	return []map[string]any{
		{"method": "menus/set", "params": map[string]any{"place": menuForStatus, "item": "ghost", "items": modelMenuItems(current, menuForStatus)}},
		{"method": "menus/set", "params": map[string]any{"place": menuForInline, "items": modelMenuItems(current, menuForInline)}},
	}
}
