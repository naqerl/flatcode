// Package session provides session management and state coordination for the OpenCode CLI client.
//
// The SharedState type provides thread-safe access to the active OpenCode session,
// input buffer, and message streaming state. It coordinates between the session fetcher,
// event subscriber, and terminal display goroutines.
package session

import (
	"context"
	"sync"

	"opencode-flat/client"
)

// SharedState coordinates session state between goroutines and the TUI
type SharedState struct {
	mu            sync.RWMutex
	activeSession *client.Session
	ready         chan struct{} // closed when session is ready
	readyOnce     sync.Once
	input         string   // current input buffer for prompt
	eventHistory  []string // history of event lines
	messageBuffer string   // buffer for accumulating message deltas
	lastMessageID string   // track current message being streamed
}

// NewSharedState creates a new SharedState instance
func NewSharedState() *SharedState {
	return &SharedState{
		ready: make(chan struct{}),
	}
}

// SetActiveSession sets the active session in a thread-safe manner
// and signals that the state is ready
func (s *SharedState) SetActiveSession(session *client.Session) {
	s.mu.Lock()
	s.activeSession = session
	s.mu.Unlock()

	// Close ready channel exactly once
	s.readyOnce.Do(func() {
		close(s.ready)
	})
}

// GetActiveSession returns the current active session in a thread-safe manner
func (s *SharedState) GetActiveSession() *client.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeSession
}

// WaitForReady blocks until a session has been selected
func (s *SharedState) WaitForReady(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// IsActiveSession checks if the given session ID matches the active session
func (s *SharedState) IsActiveSession(sessionID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.activeSession == nil {
		return false
	}
	return s.activeSession.Id == sessionID
}

// SetInput sets the current input buffer
func (s *SharedState) SetInput(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.input = text
}

// GetInput gets the current input buffer
func (s *SharedState) GetInput() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.input
}

// AddEventLine adds an event line to history
func (s *SharedState) AddEventLine(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eventHistory = append(s.eventHistory, line)
}

// GetEventHistory returns the event history
func (s *SharedState) GetEventHistory() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.eventHistory
}

// GetEventCount returns the number of accumulated events
func (s *SharedState) GetEventCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.eventHistory)
}

// AppendMessageDelta appends delta text to the message buffer for the given message ID
func (s *SharedState) AppendMessageDelta(messageID, delta string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastMessageID != messageID {
		// New message, reset buffer
		s.lastMessageID = messageID
		s.messageBuffer = ""
	}
	s.messageBuffer += delta
}

// GetMessageBuffer returns the current message buffer
func (s *SharedState) GetMessageBuffer() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.messageBuffer
}

// ClearMessageBuffer clears the message buffer
func (s *SharedState) ClearMessageBuffer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messageBuffer = ""
	s.lastMessageID = ""
}
