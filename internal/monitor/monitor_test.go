package monitor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/salmonprotocol/gateway/internal/auth"
	"github.com/salmonprotocol/gateway/internal/gateway"
	"github.com/salmonprotocol/gateway/internal/session"
	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func TestWorkersJSON(t *testing.T) {
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	out := make(chan salmonproto.Envelope, 4)
	rp := salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-a", Alias: "a", Version: "1.0.0", Tags: []string{"nlp"}, MaxConcurrency: 2, CostHint: 1.5},
		Tools:  []salmonproto.Tool{{Name: "echo"}, {Name: "greet"}},
	}
	if err := gw.Admit(rp, session.New("a", 2, out)); err != nil {
		t.Fatal(err)
	}

	m := New(gw)
	rec := httptest.NewRecorder()
	m.WorkersJSON(rec, httptest.NewRequest(http.MethodGet, "/api/workers", nil))

	var body struct {
		Workers []struct {
			Alias string   `json:"alias"`
			Tools []string `json:"tools"`
		} `json:"workers"`
		WorkerCount int `json:"worker_count"`
		ToolCount   int `json:"tool_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.WorkerCount != 1 || body.ToolCount != 2 {
		t.Fatalf("counts wrong: %+v", body)
	}
	if body.Workers[0].Alias != "a" || len(body.Workers[0].Tools) != 2 {
		t.Fatalf("worker wrong: %+v", body.Workers)
	}
}

func TestMetrics(t *testing.T) {
	gw := gateway.New(auth.NewPubkeyAuthenticator(map[string]string{}))
	out := make(chan salmonproto.Envelope, 4)
	rp := salmonproto.RegisterPayload{
		Worker: salmonproto.Worker{ID: "id-a", Alias: "a", MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "echo"}, {Name: "greet"}},
	}
	if err := gw.Admit(rp, session.New("a", 2, out)); err != nil {
		t.Fatal(err)
	}
	m := New(gw)
	rec := httptest.NewRecorder()
	m.Metrics(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "salmon_workers 1") || !strings.Contains(body, "salmon_tools 2") {
		t.Fatalf("bad metrics: %s", body)
	}
}

func TestDashboardServesHTML(t *testing.T) {
	m := New(gateway.New(auth.NewPubkeyAuthenticator(map[string]string{})))
	rec := httptest.NewRecorder()
	m.Dashboard(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct == "" || rec.Body.Len() == 0 {
		t.Fatalf("expected html body, got ct=%q len=%d", ct, rec.Body.Len())
	}
}
