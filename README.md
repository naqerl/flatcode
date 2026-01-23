# OpenCode Flat CLI Client

A Bubbletea-based CLI client for interacting with OpenCode.

## Features

- **Session Management**: Automatically fetches and selects the most recently updated session
- **Real-time Events**: Subscribes to OpenCode events and filters them to show only the active session
- **Interactive Prompt**: Send messages to the active session via an always-visible bottom prompt
- **Natural Scrolling**: All logs and events scroll naturally in the terminal (tmux-compatible)

## Prerequisites

- Go 1.25.5 or later
- OpenCode server running on `http://127.0.0.1:4096`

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
```

## Usage

1. **Startup**: The client connects to OpenCode and fetches sessions for the current directory
2. **Session Selection**: The most recently updated session is automatically selected as active
3. **Event Display**: Events from the active session are displayed as they arrive
4. **Send Messages**: Type your message in the prompt and press Enter to send
5. **Exit**: Press Ctrl+C to quit

## Architecture

### Files

- `main.go` - Entry point, coordinates session fetching, event subscription, and TUI
- `state.go` - SharedState type for thread-safe session coordination
- `tui.go` - Bubbletea model implementing the interactive TUI
- `client/` - Auto-generated API client (do not edit manually)

### How It Works

1. **Session Fetching** (`listSessions`):
   - Fetches sessions from OpenCode API filtered by current directory
   - Sorts by `Time.Updated` descending
   - Sets the first session as active in SharedState

2. **Event Filtering** (`subscribeToEvents`):
   - Waits for session to be ready
   - Subscribes to Server-Sent Events (SSE) from OpenCode
   - Filters events to only show:
     - Events with `sessionID` matching the active session
     - Session-less events (TUI commands, VCS updates, etc.)
   - Sends filtered events to Bubbletea via channel

3. **TUI** (`tui.go`):
   - Displays events as they arrive (formatted output)
   - Shows input prompt at bottom using `bubbles/textinput`
   - Sends messages via `SessionPromptAsync` (non-blocking)
   - All output prints to stdout, scrolls naturally in terminal

### Event Types Handled

- **Session Events**: `session.status`, `session.idle`, `session.error`
- **Message Events**: `message.updated`, `message.part.updated` (streaming deltas)
- **TUI Events**: `tui.toast.show`, `tui.prompt.append`
- **Generic Events**: All other events displayed with JSON formatting

## Implementation Details

### Thread Safety

- `SharedState` uses `sync.RWMutex` for safe concurrent access
- Event channel provides safe communication between goroutines
- Bubbletea handles its own concurrency via the Elm architecture

### API Usage

- **SessionList**: Fetches sessions with directory filtering
- **EventSubscribe**: SSE stream for real-time events
- **SessionPromptAsync**: Sends messages asynchronously (responses via events)

### Scrolling Behavior

Unlike traditional TUI applications that manage viewports, this client:
- Prints all logs directly to stdout with newlines
- Lets the terminal handle scrolling naturally
- Works seamlessly with tmux scrollback
- Keeps prompt at bottom via Bubbletea's view rendering

## Troubleshooting

### "could not open a new TTY"
The client needs to run in a proper terminal. This error occurs when stdin is not a TTY.

### "Failed to list sessions"
Ensure the OpenCode server is running on `http://127.0.0.1:4096`.

### "No sessions found"
The client filters sessions by the current working directory. Make sure you're in a directory with OpenCode sessions.

### Events not appearing
Events are filtered to the active session. If you interact with a different session in the browser, those events won't appear.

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
