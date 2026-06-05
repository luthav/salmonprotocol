package salmonproto

import "testing"

func TestEnvelopeRoundTrip(t *testing.T) {
	e := Envelope{V: 1, Type: "sys.ping", ID: "id-1", Ts: 1730000000, Payload: []byte(`{}`)}
	raw, err := Encode(e)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := Decode(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Type != "sys.ping" || got.ID != "id-1" || got.V != 1 {
		t.Fatalf("mismatch: %+v", got)
	}
}

func TestDecodeRejectsBadJSON(t *testing.T) {
	if _, err := Decode([]byte("not json")); err == nil {
		t.Fatal("expected error for bad json")
	}
}
