package hub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ivan/rmm/pkg/protocol"
)

var (
	ErrAgentOffline = errors.New("agent is currently offline")
)

type pendingBackstage struct {
	agentID string
	ch      chan protocol.BackstageResponse
}

// TermSession represents an active interactive PTY/ConPTY bridge between a technician browser and an endpoint agent.
type TermSession struct {
	ID       string
	AgentID  string
	OutputCh chan []byte
	ClosedCh chan protocol.TermClosedPayload

	hub       *Hub
	closeOnce sync.Once
}

func (ts *TermSession) WriteInput(ctx context.Context, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return ts.hub.sendToAgent(ctx, ts.AgentID, protocol.MsgTermInput, protocol.TermInputPayload{
		SessionID:  ts.ID,
		DataBase64: base64.StdEncoding.EncodeToString(data),
	})
}

func (ts *TermSession) Resize(ctx context.Context, cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return ts.hub.sendToAgent(ctx, ts.AgentID, protocol.MsgTermResize, protocol.TermResizePayload{
		SessionID: ts.ID,
		Cols:      cols,
		Rows:      rows,
	})
}

func (ts *TermSession) Close(ctx context.Context) {
	ts.closeOnce.Do(func() {
		ts.hub.removeTermSession(ts.ID)
		_ = ts.hub.sendToAgent(ctx, ts.AgentID, protocol.MsgTermClose, protocol.TermClosePayload{
			SessionID: ts.ID,
		})
	})
}

func (h *Hub) sendToAgent(ctx context.Context, agentID, msgType string, payload any) error {
	h.mu.RLock()
	ac, ok := h.conns[agentID]
	h.mu.RUnlock()
	if !ok {
		return ErrAgentOffline
	}
	return ac.send(ctx, msgType, payload)
}

// CallBackstage invokes a live zero-interruption troubleshooting RPC on an online agent and waits for its response.
func (h *Hub) CallBackstage(ctx context.Context, agentID string, req protocol.BackstageRequest) (*protocol.BackstageResponse, error) {
	if req.RequestID == "" {
		req.RequestID = uuid.NewString()
	}

	ch := make(chan protocol.BackstageResponse, 1)
	h.liveMu.Lock()
	h.pendingBackstage[req.RequestID] = &pendingBackstage{agentID: agentID, ch: ch}
	h.liveMu.Unlock()

	defer func() {
		h.liveMu.Lock()
		delete(h.pendingBackstage, req.RequestID)
		h.liveMu.Unlock()
	}()

	if err := h.sendToAgent(ctx, agentID, protocol.MsgBackstageReq, req); err != nil {
		return nil, err
	}

	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("agent disconnected during backstage request")
		}
		return &resp, nil
	case <-waitCtx.Done():
		return nil, fmt.Errorf("backstage request timed out: %w", waitCtx.Err())
	}
}

// OpenTerminal starts an interactive ConPTY/PTY shell on an online agent and returns a streaming TermSession.
func (h *Hub) OpenTerminal(ctx context.Context, agentID, shell string, cols, rows int) (*TermSession, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 34
	}
	if shell == "" {
		shell = "powershell"
	}

	sess := &TermSession{
		ID:       uuid.NewString(),
		AgentID:  agentID,
		OutputCh: make(chan []byte, 256),
		ClosedCh: make(chan protocol.TermClosedPayload, 1),
		hub:      h,
	}

	h.liveMu.Lock()
	h.termSessions[sess.ID] = sess
	h.liveMu.Unlock()

	err := h.sendToAgent(ctx, agentID, protocol.MsgTermOpen, protocol.TermOpenPayload{
		SessionID: sess.ID,
		Shell:     shell,
		Cols:      cols,
		Rows:      rows,
	})
	if err != nil {
		h.removeTermSession(sess.ID)
		return nil, err
	}
	return sess, nil
}

func (h *Hub) removeTermSession(sessionID string) {
	h.liveMu.Lock()
	delete(h.termSessions, sessionID)
	h.liveMu.Unlock()
}

func (h *Hub) handleBackstageResponse(raw json.RawMessage) {
	var resp protocol.BackstageResponse
	if json.Unmarshal(raw, &resp) != nil || resp.RequestID == "" {
		return
	}
	h.liveMu.Lock()
	p, ok := h.pendingBackstage[resp.RequestID]
	if ok {
		delete(h.pendingBackstage, resp.RequestID)
	}
	h.liveMu.Unlock()
	if ok && p != nil {
		select {
		case p.ch <- resp:
		default:
		}
	}
}

func (h *Hub) handleTermOutput(raw json.RawMessage) {
	var out protocol.TermOutputPayload
	if json.Unmarshal(raw, &out) != nil || out.SessionID == "" {
		return
	}
	data, err := base64.StdEncoding.DecodeString(out.DataBase64)
	if err != nil || len(data) == 0 {
		return
	}
	h.liveMu.RLock()
	sess, ok := h.termSessions[out.SessionID]
	h.liveMu.RUnlock()
	if !ok || sess == nil {
		return
	}
	select {
	case sess.OutputCh <- data:
	default:
		// Drop chunk only if browser consumer is completely stalled
	}
}

func (h *Hub) handleTermClosed(raw json.RawMessage) {
	var closed protocol.TermClosedPayload
	if json.Unmarshal(raw, &closed) != nil || closed.SessionID == "" {
		return
	}
	h.liveMu.Lock()
	sess, ok := h.termSessions[closed.SessionID]
	if ok {
		delete(h.termSessions, closed.SessionID)
	}
	h.liveMu.Unlock()
	if ok && sess != nil {
		select {
		case sess.ClosedCh <- closed:
		default:
		}
	}
}

func (h *Hub) cleanupLiveForAgent(agentID string) {
	h.liveMu.Lock()
	for reqID, p := range h.pendingBackstage {
		if p.agentID == agentID {
			delete(h.pendingBackstage, reqID)
			close(p.ch)
		}
	}
	var toNotify []*TermSession
	for sid, ts := range h.termSessions {
		if ts.AgentID == agentID {
			delete(h.termSessions, sid)
			toNotify = append(toNotify, ts)
		}
	}
	h.liveMu.Unlock()

	for _, ts := range toNotify {
		select {
		case ts.ClosedCh <- protocol.TermClosedPayload{SessionID: ts.ID, ExitCode: -1, Error: "agent disconnected"}:
		default:
		}
	}
}
