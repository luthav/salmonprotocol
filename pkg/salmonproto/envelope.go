package salmonproto

import "encoding/json"

// Envelope is the single-frame JSON wrapper for every Salmon message.
type Envelope struct {
	V       int             `json:"v"`
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Corr    string          `json:"corr,omitempty"`
	Ts      int64           `json:"ts"`
	Payload json.RawMessage `json:"payload"`
}

// Encode serializes an Envelope to its JSON wire form.
func Encode(e Envelope) ([]byte, error) { return json.Marshal(e) }

// Decode parses an Envelope from its JSON wire form.
func Decode(raw []byte) (Envelope, error) {
	var e Envelope
	err := json.Unmarshal(raw, &e)
	return e, err
}
