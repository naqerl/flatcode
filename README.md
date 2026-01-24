# OpenCode Flat CLI Client

A terminal CLI client for interacting with OpenCode AI coding assistant.

## Features

- **Session Management**: Automatically fetches and selects the most recently updated session
- **Real-time Events**: Subscribes to OpenCode events and filters them to show only the active session
- **Interactive Prompt**: Send messages to the active session via an always-visible bottom prompt
- **Natural Scrolling**: All logs and events scroll naturally in the terminal (tmux-compatible)

## Prerequisites

- Go 1.25.5 or later
- OpenCode server running (default: `http://127.0.0.1:4096`)

## Building

```bash
# Build the binary
go build

# Or use make
make fmt    # Format code
make vet    # Lint code
```

## Running

```bash
# Run directly
go run .

# Or run the compiled binary
./opencode-flat

# With custom configuration
export OPENCODE_SERVER_PORT=8080
export OPENCODE_VERBOSE_EVENTS=true
./opencode-flat
```

## Configuration

The CLI can be configured via environment variables:

- `OPENCODE_SERVER_URL` - Server base URL (default: `http://127.0.0.1`)
- `OPENCODE_SERVER_PORT` - Server port (default: `4096`)
- `OPENCODE_EVENT_BUFFER` - Event channel buffer size (default: `100`)
- `OPENCODE_VERBOSE_EVENTS` - Show all events including noise (default: `false`)
- `OPENCODE_LOG_LEVEL` - Logging level (default: `info`)

See `.env.example` for a template configuration file.

## Usage

1. **Startup**: The client connects to OpenCode and fetches sessions for the current directory
2. **Session Selection**: The most recently updated session is automatically selected as active
3. **Event Display**: Events from the active session are displayed as they arrive
4. **Send Messages**: Type your message in the prompt and press Enter to send
5. **Exit**: Press Ctrl+C to quit

## Architecture

### Package Structure

```
opencode-flat/
├── main.go              # Application entry point and orchestration
├── config/              # Environment-based configuration
├── internal/            # Shared constants and internal utilities
├── session/             # Session management and state coordination
│   ├── state.go        # Thread-safe shared state
│   └── manager.go      # Session selection and API operations
├── events/              # Event handling and formatting
│   ├── subscriber.go   # SSE stream subscription
│   ├── parser.go       # Event parsing
│   ├── formatter.go    # Event display formatting
│   ├── helpers.go      # Utility functions
│   └── types.go        # Event type constants
├── terminal/            # Terminal I/O handling
│   ├── cursor.go       # Cursor movement utilities
│   ├── input.go        # Raw input reading
│   └── display.go      # Display coordination
└── client/              # Auto-generated API client
```

### How It Works

The application uses a concurrent event-driven architecture with four main goroutines:

1. **Session Fetcher** (`session.ListAndSelectSession`):
   - Fetches sessions from OpenCode API filtered by current directory
   - Sorts by `Time.Updated` descending
   - Sets the most recent session as active

2. **Event Subscriber** (`events.Subscribe`):
   - Connects to Server-Sent Events (SSE) stream
   - Parses incoming events
   - Forwards events to display coordinator

3. **Input Reader** (`terminal.StartInputReader`):
   - Reads raw terminal input
   - Parses control sequences (Ctrl-A, arrows, etc.)
   - Sends input actions to display coordinator

4. **Display Coordinator** (`terminal.DisplayCoordinator`):
   - Formats and displays events
   - Handles input actions (text editing, cursor movement)
   - Sends messages to OpenCode API
   - Manages prompt line display

### Keyboard Shortcuts

The terminal provides Bash-like readline functionality:

- **Ctrl-A** - Move to beginning of line
- **Ctrl-E** - Move to end of line
- **Ctrl-W** - Delete word backward
- **Ctrl-K** - Kill to end of line
- **Ctrl-U** - Kill entire line
- **Alt-F** - Forward one word
- **Alt-B** - Backward one word
- **Arrow Keys** - Move cursor left/right
- **Backspace** - Delete character
- **Enter** - Submit message
- **Ctrl-C** - Exit

### Event Types Handled

- **Message Events**: `message.updated`, `message.part.updated` (streaming)
- **Session Events**: `session.diff`, `session.updated`, etc.
- **Permission Events**: `permission.asked`, `permission.replied`
- **Info/Error Events**: Application status messages

### Thread Safety

- `session.SharedState` uses `sync.RWMutex` for safe concurrent access
- Event channels provide safe communication between goroutines
- All terminal output coordinated through single display goroutine

## Troubleshooting

### "could not open a new TTY"
The client needs to run in a proper terminal. This error occurs when stdin is not a TTY.

### "Failed to list sessions"
Ensure the OpenCode server is running. Check server address with `OPENCODE_SERVER_URL` and `OPENCODE_SERVER_PORT`.

### "No sessions found"
The client filters sessions by the current working directory. Make sure you're in a directory with OpenCode sessions.

### Events not appearing
Set `OPENCODE_VERBOSE_EVENTS=true` to see all events. By default, noise events are filtered out.

## Development

### Regenerating the API Client

If the OpenCode API changes:

```bash
# Update oapispec.json, then:
make gen-client
```

This uses `oapi-codegen` to regenerate `client/client.go`.

### Dependencies

- `github.com/charmbracelet/bubbletea` - TUI framework
- `github.com/charmbracelet/bubbles/textinput` - Input component
- `github.com/oapi-codegen/runtime` - OpenAPI client runtime
