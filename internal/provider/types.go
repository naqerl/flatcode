package provider

import "time"

// AgentEventType represents the type of event from the agent
type AgentEventType string

const (
	// EventTypeMessagePart is emitted when a new part of a message is received
	EventTypeMessagePart AgentEventType = "message.part"
	// EventTypeMessageComplete is emitted when a message is complete
	EventTypeMessageComplete AgentEventType = "message.complete"
	// EventTypeToolCall is emitted when the agent wants to execute a tool
	EventTypeToolCall AgentEventType = "tool.call"
	// EventTypePermissionRequest is emitted when the agent needs permission
	EventTypePermissionRequest AgentEventType = "permission.request"
	// EventTypeStatus is emitted when the session status changes
	EventTypeStatus AgentEventType = "status"
	// EventTypeError is emitted when an error occurs
	EventTypeError AgentEventType = "error"
	// EventTypeConnected is emitted when successfully connected
	EventTypeConnected AgentEventType = "connected"
	// EventTypeSessionUpdated is emitted when the session is updated
	EventTypeSessionUpdated AgentEventType = "session.updated"
	// EventTypeDiff is emitted when the session diff is updated
	EventTypeDiff AgentEventType = "diff"
	// EventTypeCommandStart is emitted when a command execution starts
	EventTypeCommandStart AgentEventType = "command.start"
	// EventTypeCommandComplete is emitted when a command execution completes
	EventTypeCommandComplete AgentEventType = "command.complete"
	// EventTypeQuestionAsked is emitted when the server asks a question
	EventTypeQuestionAsked AgentEventType = "question.asked"
)

// AgentEvent represents an event from the agent.
// The Data field contains type-specific data that should be type-asserted
// based on the Type field.
type AgentEvent struct {
	Type AgentEventType
	Data any
}

// MessagePartData contains data for EventTypeMessagePart events.
// Providers should populate only the fields relevant to their implementation.
type MessagePartData struct {
	Content string
	Tool    string // Tool name if this is a tool call
	Agent   string // Agent name from message.info.agent
	// Provider-specific fields (optional, may be empty for generic providers)
	PartID      string     // Unique part ID (provider-specific)
	ToolDetails string     // Additional tool call details (provider-specific)
	Diffs       []DiffData // File diffs (provider-specific)
	MessageID   string     // Message ID this part belongs to (provider-specific)
	IsDelta     bool       // True if Content is a delta (incremental update) rather than complete content
}

// ToolCallData contains data for EventTypeToolCall events
type ToolCallData struct {
	Name string
}

// PermissionRequestData contains data for EventTypePermissionRequest events.
// This is a generic structure that providers can extend via the Metadata field.
type PermissionRequestData struct {
	ID        string            // Generic permission request ID
	Type      string            // Permission type/name
	Resources []string          // Resources being accessed (e.g., file patterns)
	Metadata  map[string]string // Provider-specific metadata
}

// StatusData contains data for EventTypeStatus events
type StatusData struct {
	Status string
}

// ErrorData contains data for EventTypeError events
type ErrorData struct {
	Error string
}

// ConnectedData contains data for EventTypeConnected events
type ConnectedData struct {
	Message string
}

// CommandStartData contains data for EventTypeCommandStart events
type CommandStartData struct {
	Command string
}

// CommandCompleteData contains data for EventTypeCommandComplete events
type CommandCompleteData struct {
	Command string
	Error   string
}

// QuestionOption represents a single option in a question
type QuestionOption struct {
	Label       string
	Description string
}

// QuestionAskedData contains data for EventTypeQuestionAsked events.
// This is a generic structure for interactive questions.
type QuestionAskedData struct {
	ID      string           // Generic question ID
	Prompt  string           // The question text
	Header  string           // Optional header/title
	Options []QuestionOption // Available options
	// Provider-specific context (optional)
	Context map[string]string
}

// DiffData contains data for EventTypeDiff events
type DiffData struct {
	Files []FileDiff
}

// FileDiff represents a single file diff from SSE events
type FileDiff struct {
	File      string
	Before    string
	After     string
	Additions int
	Deletions int
}

// PatchData contains data for patch parts in message history
type PatchData struct {
	Files []PatchFile
}

// PatchFile represents a file in a patch
type PatchFile struct {
	Filename string
	Diff     string // unified diff format
}

// SessionInfo contains information about the current session
type SessionInfo struct {
	ID        string
	Title     string
	Directory string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// MessageInfo contains information about a message in the session history
type MessageInfo struct {
	ID       string
	Role     string // "user" or "assistant"
	Content  string
	ToolName string     // If not empty, this is a tool call message
	Diffs    []DiffData // Optional: contains diff data for this message
	Agent    string     // Agent name that produced this message
}

// AgentInfo contains information about an available agent
type AgentInfo struct {
	Name        string
	Description string
	Color       string
	ModelID     string
	ProviderID  string
}

// ModelInfo contains information about an available model
type ModelInfo struct {
	ModelID      string
	ProviderID   string
	Name         string
	ProviderName string
}

// CommandInfo contains information about an available slash command
type CommandInfo struct {
	Name        string
	Description string
	Hints       []string
}
