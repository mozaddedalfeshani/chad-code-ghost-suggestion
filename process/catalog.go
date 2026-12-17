package main

// Every model OpenRouter offers, from its public list (no key needed), for the
// "All OpenRouter models…" picker.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const modelsEndpoint = "https://openrouter.ai/api/v1/models"

type remoteModel struct {
	id            string
	name          string
	contextLength int
}

// fetchModels lists OpenRouter's models, sorted by name. Ids that don't look
// like OpenRouter ids are dropped.
func fetchModels(ctx context.Context, endpoint string, timeout time.Duration) ([]remoteModel, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("can't reach OpenRouter: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("OpenRouter's model list answered %d", response.StatusCode)
	}

	var list struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
	}
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("OpenRouter's model list is unreadable: %w", err)
	}

	models := make([]remoteModel, 0, len(list.Data))
	for _, m := range list.Data {
		if !validModelID(m.ID) {
			continue
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = m.ID
		}
		models = append(models, remoteModel{id: m.ID, name: name, contextLength: m.ContextLength})
	}
	sort.SliceStable(models, func(i, j int) bool { return strings.ToLower(models[i].name) < strings.ToLower(models[j].name) })
	return models, nil
}

// contextSize is a model's context window, short: 131072 -> "131K".
func contextSize(tokens int) string {
	switch {
	case tokens <= 0:
		return ""
	case tokens >= 1_000_000:
		return strings.TrimSuffix(strconv.FormatFloat(float64(tokens)/1_000_000, 'f', 1, 64), ".0") + "M"
	default:
		return strconv.Itoa(tokens/1000) + "K"
	}
}
