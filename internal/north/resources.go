package north

import (
	"encoding/json"

	"github.com/salmonprotocol/gateway/internal/registry"
)

const (
	workersURI      = "salmon://workers"
	workerURIPrefix = "salmon://workers/"
)

func workerURI(alias string) string { return workerURIPrefix + alias }

type toolView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type workerView struct {
	Alias          string     `json:"alias"`
	ID             string     `json:"id"`
	Version        string     `json:"version"`
	Tags           []string   `json:"tags"`
	MaxConcurrency int        `json:"max_concurrency"`
	CostHint       float64    `json:"cost_hint"`
	Tools          []toolView `json:"tools"`
}

func viewOf(e registry.Entry) workerView {
	tools := make([]toolView, 0, len(e.Tools))
	for _, t := range e.Tools {
		tools = append(tools, toolView{Name: t.Name, Description: t.Description})
	}
	tags := e.Worker.Tags
	if tags == nil {
		tags = []string{}
	}
	return workerView{
		Alias:          e.Worker.Alias,
		ID:             e.Worker.ID,
		Version:        e.Worker.Version,
		Tags:           tags,
		MaxConcurrency: e.Worker.MaxConcurrency,
		CostHint:       e.Worker.CostHint,
		Tools:          tools,
	}
}

func workerContextJSON(e registry.Entry) []byte {
	b, _ := json.Marshal(viewOf(e))
	return b
}

func workersListJSON(entries []registry.Entry) []byte {
	views := make([]workerView, 0, len(entries))
	for _, e := range entries {
		views = append(views, viewOf(e))
	}
	b, _ := json.Marshal(map[string]any{"workers": views})
	return b
}
