package salmonproto

import "encoding/json"

// Message type identifiers. Namespaced by lifecycle phase.
const (
	TypeConnHello     = "conn.hello"
	TypeConnChallenge = "conn.challenge"
	TypeConnAuth      = "conn.auth"
	TypeConnWelcome   = "conn.welcome"
	TypeConnReject    = "conn.reject"

	TypeWorkerRegister = "worker.register"
	TypeWorkerWelcome  = "worker.welcome"
	TypeWorkerReject   = "worker.reject"
	TypeWorkerUpdate   = "worker.update"
	TypeWorkerGoodbye  = "worker.goodbye"

	TypeTaskDispatch = "task.dispatch"
	TypeTaskProgress = "task.progress"
	TypeTaskResult   = "task.result"
	TypeTaskError    = "task.error"
	TypeTaskCancel   = "task.cancel"

	TypeSysPing  = "sys.ping"
	TypeSysPong  = "sys.pong"
	TypeSysError = "sys.error"
)

// Worker is a worker's self-declared spec (admission + routing metadata).
type Worker struct {
	ID             string   `json:"id"`
	Alias          string   `json:"alias"`
	Version        string   `json:"version"`
	Tags           []string `json:"tags"`
	MaxConcurrency int      `json:"max_concurrency"`
	CostHint       float64  `json:"cost_hint"`
}

// Tool is an MCP-compatible tool declaration.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type HelloPayload struct {
	WorkerID      string `json:"worker_id"`
	Alias         string `json:"alias"`
	Pubkey        string `json:"pubkey"`
	ProtoVersions []int  `json:"proto_versions"`
}

type ChallengePayload struct {
	Nonce          string `json:"nonce"`
	ServerVersions []int  `json:"server_versions"`
}

type AuthPayload struct {
	Signature string `json:"signature"`
}

type WelcomePayload struct {
	SessionID          string `json:"session_id"`
	HeartbeatIntervalS int    `json:"heartbeat_interval_s"`
}

type RejectPayload struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

type RegisterPayload struct {
	Worker Worker `json:"worker"`
	Tools  []Tool `json:"tools"`
}

type DispatchPayload struct {
	TaskID        string          `json:"task_id"`
	Tool          string          `json:"tool"`
	Input         json.RawMessage `json:"input"`
	ProgressToken string          `json:"progress_token,omitempty"`
}

type ProgressPayload struct {
	TaskID   string   `json:"task_id"`
	Progress float64  `json:"progress"`
	Total    *float64 `json:"total,omitempty"`
	Message  string   `json:"message,omitempty"`
}

type ResultPayload struct {
	TaskID string          `json:"task_id"`
	Result json.RawMessage `json:"result"`
}

type TaskErrorPayload struct {
	TaskID  string          `json:"task_id"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type CancelPayload struct {
	TaskID string `json:"task_id"`
	Reason string `json:"reason"`
}
