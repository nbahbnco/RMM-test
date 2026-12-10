package terminal

import (
	"context"
	"encoding/base64"
	"fmt"
	"sync"
)

type OutputFunc func(sessionID string, data []byte)
type ClosedFunc func(sessionID string, exitCode int, errMsg string)

type ptySession interface {
	Write(data []byte) error
	Resize(cols, rows int) error
	Close() error
}

// Manager tracks active interactive PTY/ConPTY sessions on an agent.
type Manager struct {
	onOutput OutputFunc
	onClosed ClosedFunc

	mu       sync.Mutex
	sessions map[string]ptySession
}

func NewManager(onOutput OutputFunc, onClosed ClosedFunc) *Manager {
	return &Manager{
		onOutput: onOutput,
		onClosed: onClosed,
		sessions: make(map[string]ptySession),
	}
}

func (m *Manager) Open(ctx context.Context, sessionID, shell string, cols, rows int) error {
	if sessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 34
	}

	m.mu.Lock()
	if prev, ok := m.sessions[sessionID]; ok {
		delete(m.sessions, sessionID)
		m.mu.Unlock()
		_ = prev.Close()
	} else {
		m.mu.Unlock()
	}

	sess, err := startPlatformPTY(ctx, sessionID, shell, cols, rows,
		func(data []byte) {
			if m.onOutput != nil && len(data) > 0 {
				m.onOutput(sessionID, data)
			}
		},
		func(exitCode int, errMsg string) {
			m.mu.Lock()
			delete(m.sessions, sessionID)
			m.mu.Unlock()
			if m.onClosed != nil {
				m.onClosed(sessionID, exitCode, errMsg)
			}
		},
	)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.sessions[sessionID] = sess
	m.mu.Unlock()
	return nil
}

func (m *Manager) WriteBase64(sessionID, dataB64 string) error {
	data, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return err
	}
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("terminal session %q not found", sessionID)
	}
	return sess.Write(data)
}

func (m *Manager) Resize(sessionID string, cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return sess.Resize(cols, rows)
}

func (m *Manager) Close(sessionID string) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if ok && sess != nil {
		_ = sess.Close()
	}
}

func (m *Manager) CloseAll() {
	m.mu.Lock()
	list := make([]ptySession, 0, len(m.sessions))
	for id, s := range m.sessions {
		list = append(list, s)
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	for _, s := range list {
		_ = s.Close()
	}
}
