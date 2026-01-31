package provider

import "context"

// AgentProvider is an abstraction for AI agent interactions.
// It provides a provider-agnostic interface for sending messages,
// receiving events, and managing sessions.
type AgentProvider interface {
	// Init initializes the provider (connect, authenticate, select session, etc.)
	Init(ctx context.Context) error

	// SendMessage sends a user message to the agent
	SendMessage(ctx context.Context, text string) error

	// Events returns the event channel for receiving updates from the agent
	Events() <-chan AgentEvent

	// Session returns the current session information
	Session() *SessionInfo

	// ListSessions returns all available sessions
	ListSessions(ctx context.Context) ([]SessionInfo, error)

	// SetSession switches to an existing session by ID and returns message history
	SetSession(ctx context.Context, sessionID string) ([]MessageInfo, error)

	// Agent returns the current agent information
	Agent() *AgentInfo

	// ListAgents returns all available agents
	ListAgents(ctx context.Context) ([]AgentInfo, error)

	// SetAgent switches to an agent by name
	SetAgent(ctx context.Context, agentName string) error

	// ListModels returns all available models across all providers
	ListModels(ctx context.Context) ([]ModelInfo, error)

	// SetModel switches to a model by provider/model slug
	SetModel(ctx context.Context, providerID, modelID string) error

	// CurrentModel returns the currently selected model
	CurrentModel() *ModelInfo

	// ListCommands returns all available slash commands
	ListCommands(ctx context.Context) ([]CommandInfo, error)

	// ExecuteCommand executes a slash command by name asynchronously
	// Events are sent to indicate start and completion of command execution
	ExecuteCommand(ctx context.Context, commandName string, arguments []string)

	// RespondToPermission responds to a permission request from the agent
	// response: "once", "always", or "reject"
	// Returns an error if the response could not be sent
	RespondToPermission(ctx context.Context, permissionID string, response string) error

	// Close closes the provider and cleans up resources
	Close() error
}
