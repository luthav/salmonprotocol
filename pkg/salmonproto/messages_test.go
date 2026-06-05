package salmonproto

import (
	"encoding/json"
	"testing"
)

func TestRegisterPayloadRoundTrip(t *testing.T) {
	p := RegisterPayload{
		Worker: Worker{ID: "wrk_1", Alias: "sum-1", Version: "1.0.0", Tags: []string{"nlp"}, MaxConcurrency: 4, CostHint: 1.0},
		Tools:  []Tool{{Name: "summarize", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	}
	raw, _ := json.Marshal(p)
	var got RegisterPayload
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Worker.Alias != "sum-1" || got.Tools[0].Name != "summarize" {
		t.Fatalf("mismatch: %+v", got)
	}
}

func TestTypeConstants(t *testing.T) {
	if TypeTaskDispatch != "task.dispatch" || TypeConnHello != "conn.hello" {
		t.Fatal("type constant mismatch")
	}
}
