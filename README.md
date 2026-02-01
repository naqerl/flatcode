# FlatCode

A lightweight, UNIX-philosophy-compliant TUI interface for LLM agents. FlatCode puts the agent first—not the backend.

## Philosophy

FlatCode is built on the belief that AI agent interfaces should:

- **Put agents first**: The interface serves the agent, not the other way around
- **Respect the UNIX philosophy**: Work seamlessly with existing terminal tools, multiplexers (tmux, screen), and shell workflows
- **Stay out of the way**: Provide access to native terminal scrollback instead of managing its own buffer
- **Be modular**: Allow swapping components (diff renderers, pickers, backends) based on user preference
- **Work everywhere**: Be usable on mobile devices without sacrificing desktop experience
- **Be backend-agnostic**: Support multiple LLM backends, not locked to a single provider

## Why FlatCode?

### Agent-First Design
Unlike tools that are built around a specific backend, FlatCode is built around the agent experience. The current OpenCode backend is just one implementation—swap it out for a native LLM provider, local model, or any other backend that speaks the agent protocol.

### Compared to OpenCode
- **More screen real estate**: See more than 5 lines of actual content (no excessive chrome or wasted space)
- **Better terminal integration**: Native scrollback access, works with your existing tmux/screen workflow
- **Backend independence**: Not tied to OpenCode's architecture or resource usage

### Compared to Claude Code
- **No flickering**: Stable, predictable rendering without game-engine-style animations
- **Lighter resource usage**: No heavy graphical overhead
- **True terminal native**: Works with your shell history, copy/paste, and terminal features

## Features

### Core Capabilities
- **Session Management**: Create, switch, and manage multiple conversation sessions
- **Agent Selection**: Choose from available agents for different tasks
- **Model Selection**: Switch between LLM models on the fly
- **Tool Integration**: Automatic tool calling (bash, file operations, edits, etc.)
- **Permission System**: Granular control over tool execution
- **Real-time Streaming**: See responses as they're generated

### Modular Components

#### Diff Rendering
Currently supports:
- **Delta** (default): Syntax-highlighted diffs with git-style output
- **Native**: Built-in Go diff implementation (no external dependencies)

Configure via `FLATCODE_DIFF_RENDERER` environment variable.

#### Pickers
Currently uses:
- **Bubble Tea native picker**: Lightweight, keyboard-driven selection interface

Future: Support for custom picker implementations (fzf, skim, etc.)

### Mobile-First Design
- **Large touch targets**: Easy to tap on small screens
- **Minimal chrome**: Maximum content visibility
- **Keyboard shortcut friendly**: Ctrl+X for command palette, etc.
- **Responsive layout**: Adapts to terminal size

## Architecture

### Agent-First, Backend-Agnostic

FlatCode is designed around the agent experience, not any particular backend:

**Current Backend**: OpenCode server
- Provides session management, agent orchestration, tool execution
- Note: Can be resource-intensive; will be replaced

**Planned Backends**:
- **Native**: Direct LLM API integration (OpenAI, Anthropic, etc.)
- **Local**: Ollama, llama.cpp, or other local model runners
- **Custom**: Any backend implementing the agent protocol

The TUI is completely decoupled from the backend. Swap providers without changing the interface.

### Provider Pattern
Backends implement the `AgentProvider` interface:
- Session management
- Event streaming (SSE)
- Tool execution
- Permission handling

### Event-Driven Design
- SSE (Server-Sent Events) for real-time streaming
- Event types: messages, tool calls, permissions, questions, diffs
- Non-blocking UI updates

## Building and Running

**Use the Makefile for all build and run operations:**

```bash
# Build the binary
make build

# Build and run
make run

# Run with live reload (requires air)
make dev

# Run tests
make test

# Format and lint
make lint

# Show all available targets
make help
```

## Configuration

Copy `.env.example` to `.env` and adjust values:

```bash
cp .env.example .env
```

Environment variables:
- `FLATCODE_PROVIDER`: Backend provider (default: `opencode`)
- `FLATCODE_DIFF_RENDERER`: Diff tool (`delta` or `native`)
- `FLATCODE_SERVER_URL`: OpenCode server URL
- `FLATCODE_LOG_LEVEL`: Logging level (`debug`, `info`, `warn`, `error`)

## Usage

### Basic Interaction
```
Type your message and press Enter
Ctrl+X - Open command palette
Ctrl+C - Cancel current operation
Ctrl+G - Stop current session
```

### Commands
- `/init` - Initialize new session
- `/review` - Code review mode
- `/commit` - Git commit helper
- `/memory` - Memory management
- Plus agent-specific commands

### Keyboard Shortcuts
- Arrow keys / Vim keys - Navigate picker
- Enter - Select item
- Escape / Ctrl+C - Cancel

## Development

### Project Structure
```
internal/
  app/          - Application lifecycle
  config/       - Configuration management
  provider/     - LLM backend abstraction
    opencode/   - OpenCode implementation
  ui/           - TUI components
    diff/       - Diff renderers (delta, native)
    picker/     - Selection interface
    theme/      - Color schemes and styling
```

### Adding a New Diff Renderer
1. Implement the `Renderer` interface in `internal/ui/diff/`
2. Add factory case in `renderer.go`
3. Set `FLATCODE_DIFF_RENDERER` to your renderer name

### Adding a New Provider
1. Implement `AgentProvider` interface
2. Handle event types: messages, tools, permissions, etc.
3. Register in provider factory

## Roadmap

- [ ] Native LLM provider (OpenAI, Anthropic, etc.)
- [ ] Custom picker support (fzf integration)
- [ ] Plugin system for custom tools
- [ ] Session export/import
- [ ] Multi-agent orchestration
- [ ] Mobile-optimized layouts

## License

MIT

## Contributing

Contributions welcome! Focus areas:
- Additional diff renderers
- New provider implementations
- Mobile UX improvements
- Performance optimizations
