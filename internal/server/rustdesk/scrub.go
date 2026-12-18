package rustdesk

import (
	"sync"
	"time"
)

const (
	// DefaultOTPTTLMinutes is the default lifetime of a JIT RustDesk OTP before
	// automatic server-side rotation to an unknown throwaway password.
	DefaultOTPTTLMinutes = 15
	// MaxOTPTTLMinutes caps technician-requested OTP lifetimes.
	MaxOTPTTLMinutes = 120
)

// ScrubScheduler tracks one pending automatic OTP scrub timer per agent.
// Scheduling a new timer for an agent atomically cancels any earlier pending
// timer for that same agent so an older session's expiry never invalidates a
// newly issued OTP.
type ScrubScheduler struct {
	mu      sync.Mutex
	timers  map[string]*scrubEntry
	stopped bool
}

type scrubEntry struct {
	timer *time.Timer
}

// NewScrubScheduler returns a ready-to-use per-agent OTP scrub scheduler.
func NewScrubScheduler() *ScrubScheduler {
	return &ScrubScheduler{
		timers: make(map[string]*scrubEntry),
	}
}

// Schedule arms a one-shot timer for agentID that invokes fn after ttl.
// If ttl <= 0 or the scheduler has been stopped, any existing timer for agentID
// is cancelled and the zero time is returned.
func (s *ScrubScheduler) Schedule(agentID string, ttl time.Duration, fn func()) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, ok := s.timers[agentID]; ok {
		prev.timer.Stop()
		delete(s.timers, agentID)
	}
	if s.stopped || ttl <= 0 || fn == nil {
		return time.Time{}
	}

	// Pointer identity prevents a stale timer callback racing with Schedule/Cancel
	// from clearing a newer entry.
	entry := &scrubEntry{}
	entry.timer = time.AfterFunc(ttl, func() {
		s.mu.Lock()
		cur, ok := s.timers[agentID]
		if !ok || cur != entry || s.stopped {
			s.mu.Unlock()
			return
		}
		delete(s.timers, agentID)
		s.mu.Unlock()
		fn()
	})
	s.timers[agentID] = entry
	return time.Now().UTC().Add(ttl)
}

// Cancel stops and removes any pending scrub timer for agentID.
func (s *ScrubScheduler) Cancel(agentID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.timers[agentID]
	if !ok {
		return false
	}
	prev.timer.Stop()
	delete(s.timers, agentID)
	return true
}

// Pending reports how many agents currently have an armed OTP scrub timer.
func (s *ScrubScheduler) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.timers)
}

// StopAll stops every pending timer and prevents new timers from being armed.
func (s *ScrubScheduler) StopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	for id, entry := range s.timers {
		entry.timer.Stop()
		delete(s.timers, id)
	}
}
