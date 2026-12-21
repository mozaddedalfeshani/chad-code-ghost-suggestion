package main

// The model menu on Chad's ✦ inline-suggestions button, filled at run time
// (menus/set, Chad 0.8.84). Chad adds its own on/off toggle last. The model
// name next to ✦ is only text (status.go), so there is one button for one job.

// modelMenuItems lists the presets (ticked when in use), the model in use when
// it isn't a preset, then "All OpenRouter models…".
func modelMenuItems(current string) []map[string]any {
	items := make([]map[string]any, 0, len(presetModels)+2)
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
	return append(items, map[string]any{"title": "All OpenRouter models…", "command": "openrouter-ghost.pick_model", "group": "2_more"})
}

// modelMenuMessage is the menus/set notification for the ✦ button.
func modelMenuMessage(current string) map[string]any {
	return map[string]any{"method": "menus/set", "params": map[string]any{"place": "inline", "items": modelMenuItems(current)}}
}
