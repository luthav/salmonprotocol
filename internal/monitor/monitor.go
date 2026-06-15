// Package monitor serves a basic read-only dashboard for the gateway: a JSON
// endpoint listing connected workers and an embedded HTML page that polls it.
package monitor

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/luthav/salmonprotocol/internal/gateway"
)

//go:embed dashboard.html
var dashboardHTML []byte

type Monitor struct {
	gw *gateway.Gateway
}

func New(gw *gateway.Gateway) *Monitor { return &Monitor{gw: gw} }

type workerJSON struct {
	Alias          string   `json:"alias"`
	ID             string   `json:"id"`
	Version        string   `json:"version"`
	Tags           []string `json:"tags"`
	MaxConcurrency int      `json:"max_concurrency"`
	CostHint       float64  `json:"cost_hint"`
	Tools          []string `json:"tools"`
}

// WorkersJSON serves the current registry state as JSON.
func (m *Monitor) WorkersJSON(w http.ResponseWriter, r *http.Request) {
	entries := m.gw.Registry().List()
	workers := make([]workerJSON, 0, len(entries))
	toolCount := 0
	for _, e := range entries {
		tools := make([]string, 0, len(e.Tools))
		for _, t := range e.Tools {
			tools = append(tools, t.Name)
		}
		toolCount += len(tools)
		tags := e.Worker.Tags
		if tags == nil {
			tags = []string{}
		}
		workers = append(workers, workerJSON{
			Alias:          e.Worker.Alias,
			ID:             e.Worker.ID,
			Version:        e.Worker.Version,
			Tags:           tags,
			MaxConcurrency: e.Worker.MaxConcurrency,
			CostHint:       e.Worker.CostHint,
			Tools:          tools,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"workers":      workers,
		"worker_count": len(workers),
		"tool_count":   toolCount,
	})
}

// Metrics serves Prometheus-format gauges for the current registry state.
func (m *Monitor) Metrics(w http.ResponseWriter, r *http.Request) {
	entries := m.gw.Registry().List()
	tools := 0
	for _, e := range entries {
		tools += len(e.Tools)
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = fmt.Fprintf(w, "# HELP salmon_workers Connected workers.\n# TYPE salmon_workers gauge\nsalmon_workers %d\n", len(entries))
	_, _ = fmt.Fprintf(w, "# HELP salmon_tools Federated tools.\n# TYPE salmon_tools gauge\nsalmon_tools %d\n", tools)
}

// Dashboard serves the embedded HTML monitor page at "/".
func (m *Monitor) Dashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(dashboardHTML)
}
