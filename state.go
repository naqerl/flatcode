package main

import (
	"context"
	"sync"

	"opencode-flat/client"
)

// SharedState coordinates session state between goroutines and the TUI
type SharedState struct {
	mu            sync.RWMutex
	activeSession *client.Session
	ready         chan struct{} // closed when session is selected
	readyOnce     sync.Once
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
