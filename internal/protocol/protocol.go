// Package protocol holds the subset of the Paseo daemon WebSocket protocol
// that charla uses. Unknown message types and fields are ignored so that
// newer daemons keep working as long as the fields we read stay the same.
//
// Field names were taken from Paseo 0.18.2
// (packages/protocol/dist/messages.js).
package protocol

import "encoding/json"

// ProtocolVersion is the WS_PROTOCOL_VERSION sent in hello.
const ProtocolVersion = 1

// Supported Paseo daemon versions: [MinPaseo, MaxPaseoExclusive).
const (
	MinPaseo          = "0.18.0"
	MaxPaseoExclusive = "0.19.0"
)

// Outer is the top-level frame in both directions.
type Outer struct {
	Type    string          `json:"type"`
	Message json.RawMessage `json:"message,omitempty"`
	// hello.rejected
	Reason  string   `json:"reason,omitempty"`
	Accepts []string `json:"accepts,omitempty"`
}

// Inner is a message wrapped in {"type":"session","message":...}.
type Inner struct {
	Type      string          `json:"type"`
	RequestID string          `json:"requestId,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Hello is the first frame a client sends.
type Hello struct {
	Type            string          `json:"type"`
	ClientID        string          `json:"clientId"`
	ClientType      string          `json:"clientType"`
	ProtocolVersion int             `json:"protocolVersion"`
	Auth            *Auth           `json:"auth,omitempty"`
	AppVersion      string          `json:"appVersion,omitempty"`
	Capabilities    map[string]bool `json:"capabilities,omitempty"`
}

type Auth struct {
	Kind     string `json:"kind"`
	Token    string `json:"token,omitempty"`
	Password string `json:"password,omitempty"`
}

// ClientCapabilities are the capabilities charla advertises.
// binary_chunking_v1 is deliberately absent so every frame is JSON text.
var ClientCapabilities = map[string]bool{
	"hello_rejection":             true,
	"owned_subscriptions":         true,
	"selective_agent_timeline":    true,
	"agent_active_turn_behaviors": true,
	"all_providers":               true,
}

// ServerInfo is the status payload sent after a successful hello.
type ServerInfo struct {
	Status          string         `json:"status"`
	ServerID        string         `json:"serverId"`
	ProtocolVersion int            `json:"protocolVersion,omitempty"`
	Hostname        string         `json:"hostname,omitempty"`
	Version         string         `json:"version,omitempty"`
	Features        map[string]any `json:"features,omitempty"`
}

// StatusPayload is the generic {status:...} payload of a "status" message.
type StatusPayload struct {
	Status    string         `json:"status"`
	RequestID string         `json:"requestId,omitempty"`
	AgentID   string         `json:"agentId,omitempty"`
	Agent     *AgentSnapshot `json:"agent,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// Agent status values.
const (
	StatusInitializing = "initializing"
	StatusIdle         = "idle"
	StatusRunning      = "running"
	StatusError        = "error"
	StatusClosed       = "closed"
)

type AgentMode struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type AgentUsage struct {
	InputTokens             *int64   `json:"inputTokens,omitempty"`
	OutputTokens            *int64   `json:"outputTokens,omitempty"`
	TotalCostUSD            *float64 `json:"totalCostUsd,omitempty"`
	ContextWindowMaxTokens  *int64   `json:"contextWindowMaxTokens,omitempty"`
	ContextWindowUsedTokens *int64   `json:"contextWindowUsedTokens,omitempty"`
}

type AgentSnapshot struct {
	ID                 string              `json:"id"`
	Provider           string              `json:"provider"`
	Cwd                string              `json:"cwd"`
	WorkspaceID        string              `json:"workspaceId,omitempty"`
	Model              *string             `json:"model"`
	ThinkingOptionID   *string             `json:"thinkingOptionId,omitempty"`
	CreatedAt          string              `json:"createdAt"`
	UpdatedAt          string              `json:"updatedAt"`
	LastUserMessageAt  *string             `json:"lastUserMessageAt"`
	Status             string              `json:"status"`
	CurrentModeID      *string             `json:"currentModeId"`
	AvailableModes     []AgentMode         `json:"availableModes"`
	PendingPermissions []PermissionRequest `json:"pendingPermissions"`
	LastUsage          *AgentUsage         `json:"lastUsage,omitempty"`
	LastError          *string             `json:"lastError,omitempty"`
	Title              *string             `json:"title"`
	ArchivedAt         *string             `json:"archivedAt,omitempty"`
	Internal           bool                `json:"internal,omitempty"`
}

func (a *AgentSnapshot) ModelName() string { return deref(a.Model) }
func (a *AgentSnapshot) ModeID() string    { return deref(a.CurrentModeID) }
func (a *AgentSnapshot) TitleText() string { return deref(a.Title) }
func (a *AgentSnapshot) IsArchived() bool  { return a.ArchivedAt != nil && *a.ArchivedAt != "" }

// ModeLabel returns the label of the current mode, falling back to its id.
func (a *AgentSnapshot) ModeLabel() string {
	id := a.ModeID()
	for _, m := range a.AvailableModes {
		if m.ID == id {
			return m.Label
		}
	}
	return id
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ---- Requests ----
//
// Request bodies are plain structs; the daemon client adds "type" and
// "requestId" when sending.

type FetchAgentsRequest struct {
	Scope     string    `json:"scope,omitempty"`
	Sort      []SortKey `json:"sort,omitempty"`
	Page      *Page     `json:"page,omitempty"`
	Subscribe *struct{} `json:"subscribe,omitempty"`
}

type SortKey struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

type Page struct {
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor,omitempty"`
}

type FetchAgentsResponse struct {
	RequestID      string `json:"requestId"`
	SubscriptionID string `json:"subscriptionId,omitempty"`
	Entries        []struct {
		Agent AgentSnapshot `json:"agent"`
	} `json:"entries"`
	PageInfo struct {
		NextCursor *string `json:"nextCursor"`
		HasMore    bool    `json:"hasMore"`
	} `json:"pageInfo"`
}

type AgentUpdate struct {
	Kind    string         `json:"kind"` // upsert | remove
	Agent   *AgentSnapshot `json:"agent,omitempty"`
	AgentID string         `json:"agentId,omitempty"`
}

type FetchAgentRequest struct {
	AgentID string `json:"agentId"`
}

type FetchAgentResponse struct {
	RequestID string         `json:"requestId"`
	Agent     *AgentSnapshot `json:"agent"`
	Error     *string        `json:"error"`
}

type AgentConfig struct {
	Provider string `json:"provider"`
	Cwd      string `json:"cwd"`
	ModeID   string `json:"modeId,omitempty"`
	Model    string `json:"model,omitempty"`
	Title    string `json:"title,omitempty"`
}

type CreateAgentRequest struct {
	Config AgentConfig       `json:"config"`
	Labels map[string]string `json:"labels"`
}

// Active turn behaviors for send_agent_message_request.
const (
	BehaviorInterrupt = "interrupt"
	BehaviorQueue     = "queue"
	BehaviorSteer     = "steer"
)

type SendAgentMessageRequest struct {
	AgentID            string `json:"agentId"`
	Text               string `json:"text"`
	MessageID          string `json:"messageId,omitempty"`
	ActiveTurnBehavior string `json:"activeTurnBehavior,omitempty"`
}

type SendAgentMessageResponse struct {
	RequestID      string  `json:"requestId"`
	AgentID        string  `json:"agentId"`
	Accepted       bool    `json:"accepted"`
	DeliveryStatus string  `json:"deliveryStatus,omitempty"`
	Guidance       string  `json:"guidance,omitempty"`
	Error          *string `json:"error"`
}

type CancelAgentRequest struct {
	AgentID string `json:"agentId"`
}

type SetModelRequest struct {
	AgentID string  `json:"agentId"`
	ModelID *string `json:"modelId"`
}

type SetModeRequest struct {
	AgentID string `json:"agentId"`
	ModeID  string `json:"modeId"`
}

// SetResponse is the payload of set_agent_model_response / set_agent_mode_response.
type SetResponse struct {
	RequestID string  `json:"requestId"`
	Accepted  bool    `json:"accepted"`
	Error     *string `json:"error"`
	Notice    *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"notice,omitempty"`
}

type Cursor struct {
	Epoch string `json:"epoch"`
	Seq   int64  `json:"seq"`
}

type FetchTimelineRequest struct {
	AgentID    string  `json:"agentId"`
	Direction  string  `json:"direction,omitempty"` // tail | before | after
	Cursor     *Cursor `json:"cursor,omitempty"`
	Limit      int     `json:"limit,omitempty"`
	Projection string  `json:"projection,omitempty"`
}

type TimelineEntry struct {
	Provider  string       `json:"provider"`
	Item      TimelineItem `json:"item"`
	TurnID    string       `json:"turnId,omitempty"`
	Timestamp string       `json:"timestamp"`
	SeqStart  int64        `json:"seqStart"`
	SeqEnd    int64        `json:"seqEnd"`
}

type FetchTimelineResponse struct {
	RequestID   string          `json:"requestId"`
	AgentID     string          `json:"agentId"`
	Agent       *AgentSnapshot  `json:"agent"`
	Epoch       string          `json:"epoch"`
	Reset       bool            `json:"reset"`
	StaleCursor bool            `json:"staleCursor"`
	Gap         bool            `json:"gap"`
	Entries     []TimelineEntry `json:"entries"`
	HasOlder    bool            `json:"hasOlder"`
	HasNewer    bool            `json:"hasNewer"`
	EndCursor   *Cursor         `json:"endCursor"`
	Window      struct {
		MinSeq  int64 `json:"minSeq"`
		MaxSeq  int64 `json:"maxSeq"`
		NextSeq int64 `json:"nextSeq"`
	} `json:"window"`
	Error *string `json:"error"`
}

type TimelineSubscriptionRequest struct {
	AgentIDs []string          `json:"agentIds"`
	Cursors  map[string]Cursor `json:"cursors,omitempty"`
}

type TimelineSubscriptionResponse struct {
	RequestID      string   `json:"requestId"`
	SubscriptionID string   `json:"subscriptionId,omitempty"`
	AgentIDs       []string `json:"agentIds"`
}

type ReleaseSubscriptionRequest struct {
	SubscriptionID string `json:"subscriptionId"`
}

type ListCommandsRequest struct {
	AgentID string `json:"agentId"`
}

type Command struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argumentHint"`
	Kind         string `json:"kind,omitempty"` // command | skill
}

type ListCommandsResponse struct {
	RequestID string    `json:"requestId"`
	Commands  []Command `json:"commands"`
	Error     *string   `json:"error"`
}

type ListProvidersResponse struct {
	RequestID string `json:"requestId"`
	Providers []struct {
		Provider  string `json:"provider"`
		Available bool   `json:"available"`
		Error     string `json:"error,omitempty"`
	} `json:"providers"`
}

// ---- Events ----

type AgentStream struct {
	SubscriptionID string      `json:"subscriptionId,omitempty"`
	AgentID        string      `json:"agentId"`
	Event          StreamEvent `json:"event"`
	Timestamp      string      `json:"timestamp"`
	Seq            *int64      `json:"seq,omitempty"`
	Epoch          string      `json:"epoch,omitempty"`
}

// Stream event types.
const (
	EventThreadStarted       = "thread_started"
	EventTurnStarted         = "turn_started"
	EventTurnCompleted       = "turn_completed"
	EventTurnFailed          = "turn_failed"
	EventTurnCanceled        = "turn_canceled"
	EventTimeline            = "timeline"
	EventPermissionRequested = "permission_requested"
	EventPermissionResolved  = "permission_resolved"
)

type StreamEvent struct {
	Type       string             `json:"type"`
	Provider   string             `json:"provider,omitempty"`
	TurnID     string             `json:"turnId,omitempty"`
	Item       *TimelineItem      `json:"item,omitempty"`
	Error      string             `json:"error,omitempty"`
	Reason     string             `json:"reason,omitempty"`
	Usage      *AgentUsage        `json:"usage,omitempty"`
	Request    *PermissionRequest `json:"request,omitempty"`
	RequestID  string             `json:"requestId,omitempty"`
	Resolution json.RawMessage    `json:"resolution,omitempty"`
}

// Timeline item types.
const (
	ItemUserMessage      = "user_message"
	ItemAssistantMessage = "assistant_message"
	ItemReasoning        = "reasoning"
	ItemToolCall         = "tool_call"
	ItemTodo             = "todo"
	ItemError            = "error"
	ItemNotification     = "notification"
	ItemCompaction       = "compaction"
)

type TimelineItem struct {
	Type            string          `json:"type"`
	Text            string          `json:"text,omitempty"`
	MessageID       string          `json:"messageId,omitempty"`
	ClientMessageID string          `json:"clientMessageId,omitempty"`
	CallID          string          `json:"callId,omitempty"`
	Name            string          `json:"name,omitempty"`
	Status          string          `json:"status,omitempty"`
	Error           json.RawMessage `json:"error,omitempty"`
	Detail          *ToolDetail     `json:"detail,omitempty"`
	Items           []TodoItem      `json:"items,omitempty"`
	Message         string          `json:"message,omitempty"`
	Level           string          `json:"level,omitempty"`
}

type TodoItem struct {
	Text      string `json:"text"`
	Completed bool   `json:"completed"`
	Status    string `json:"status,omitempty"`
}

// ToolDetail is the union of tool_call detail payloads, flattened.
type ToolDetail struct {
	Type        string          `json:"type"`
	Command     string          `json:"command,omitempty"`
	Cwd         string          `json:"cwd,omitempty"`
	Output      json.RawMessage `json:"output,omitempty"` // string for shell, any for unknown
	ExitCode    *float64        `json:"exitCode,omitempty"`
	FilePath    string          `json:"filePath,omitempty"`
	Content     string          `json:"content,omitempty"`
	UnifiedDiff string          `json:"unifiedDiff,omitempty"`
	OldString   string          `json:"oldString,omitempty"`
	NewString   string          `json:"newString,omitempty"`
	Query       string          `json:"query,omitempty"`
	URL         string          `json:"url,omitempty"`
	Result      string          `json:"result,omitempty"`
	Description string          `json:"description,omitempty"`
	SubAgent    string          `json:"subAgentType,omitempty"`
	Label       string          `json:"label,omitempty"`
	Text        string          `json:"text,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
}

// OutputText returns the output as text: the string itself for shell
// details, compact JSON otherwise.
func (d *ToolDetail) OutputText() string {
	return rawText(d.Output)
}

func rawText(r json.RawMessage) string {
	if len(r) == 0 || string(r) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(r, &s) == nil {
		return s
	}
	return string(r)
}

// ErrorText returns a tool_call error as text.
func (t *TimelineItem) ErrorText() string {
	return rawText(t.Error)
}

type PermissionAction struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Behavior string `json:"behavior"` // allow | deny
	Variant  string `json:"variant,omitempty"`
}

type PermissionRequest struct {
	ID          string             `json:"id"`
	Provider    string             `json:"provider"`
	Name        string             `json:"name"`
	Kind        string             `json:"kind"`
	Title       string             `json:"title,omitempty"`
	Description string             `json:"description,omitempty"`
	Input       json.RawMessage    `json:"input,omitempty"`
	Detail      *ToolDetail        `json:"detail,omitempty"`
	Actions     []PermissionAction `json:"actions,omitempty"`
}

// PermissionRequestEvent is the payload of agent_permission_request.
type PermissionRequestEvent struct {
	AgentID string            `json:"agentId"`
	Request PermissionRequest `json:"request"`
}

// PermissionResolvedEvent is the payload of agent_permission_resolved.
type PermissionResolvedEvent struct {
	AgentID   string `json:"agentId"`
	RequestID string `json:"requestId"`
}

type PermissionResponse struct {
	Behavior         string `json:"behavior"`
	SelectedActionID string `json:"selectedActionId,omitempty"`
	Interrupt        bool   `json:"interrupt,omitempty"`
}

// PermissionReply is the body of agent_permission_response. Its requestId
// is the permission request id, not an RPC correlation id.
type PermissionReply struct {
	AgentID   string             `json:"agentId"`
	RequestID string             `json:"requestId"`
	Response  PermissionResponse `json:"response"`
}

type AgentStatusEvent struct {
	AgentID string        `json:"agentId"`
	Status  string        `json:"status"`
	Info    AgentSnapshot `json:"info"`
}

type ListModelsRequest struct {
	Provider string `json:"provider"`
	Cwd      string `json:"cwd,omitempty"`
}

type Model struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault,omitempty"`
}

type ListModelsResponse struct {
	RequestID string  `json:"requestId"`
	Models    []Model `json:"models"`
	Error     *string `json:"error"`
}
