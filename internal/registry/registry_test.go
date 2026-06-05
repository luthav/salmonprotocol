package registry

import (
	"testing"

	"github.com/salmonprotocol/gateway/pkg/salmonproto"
)

func entry(alias string) Entry {
	return Entry{
		Worker: salmonproto.Worker{ID: "id-" + alias, Alias: alias, MaxConcurrency: 2},
		Tools:  []salmonproto.Tool{{Name: "summarize"}},
	}
}

func TestAddAndGetByAlias(t *testing.T) {
	r := New()
	if err := r.Add(entry("sum-1")); err != nil {
		t.Fatal(err)
	}
	got, ok := r.GetByAlias("sum-1")
	if !ok || got.Worker.Alias != "sum-1" {
		t.Fatalf("expected to find sum-1, got ok=%v", ok)
	}
}

func TestAddRejectsDuplicateAlias(t *testing.T) {
	r := New()
	_ = r.Add(entry("sum-1"))
	if err := r.Add(entry("sum-1")); err == nil {
		t.Fatal("expected ALIAS_TAKEN error")
	}
}

func TestUpdateReplacesToolsAndNotifies(t *testing.T) {
	r := New()
	_ = r.Add(entry("sum-1"))
	events := r.Subscribe()
	e2 := entry("sum-1")
	e2.Tools = []salmonproto.Tool{{Name: "greet"}}
	if err := r.Update(e2); err != nil {
		t.Fatal(err)
	}
	got, _ := r.GetByAlias("sum-1")
	if len(got.Tools) != 1 || got.Tools[0].Name != "greet" {
		t.Fatalf("tools not updated: %+v", got.Tools)
	}
	select {
	case <-events:
	default:
		t.Fatal("expected change event on update")
	}
}

func TestUpdateUnknownAliasErrors(t *testing.T) {
	r := New()
	if err := r.Update(entry("ghost")); err == nil {
		t.Fatal("expected error updating unknown alias")
	}
}

func TestRemoveEmitsChangeEvent(t *testing.T) {
	r := New()
	events := r.Subscribe()
	_ = r.Add(entry("sum-1"))
	r.Remove("sum-1")
	count := 0
	for i := 0; i < 2; i++ {
		select {
		case <-events:
			count++
		default:
		}
	}
	if count < 2 {
		t.Fatalf("expected >=2 change events, got %d", count)
	}
}
