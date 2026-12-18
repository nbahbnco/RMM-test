package rustdesk

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestScrubSchedulerFiresAndCleansUp(t *testing.T) {
	s := NewScrubScheduler()
	defer s.StopAll()

	fired := make(chan struct{}, 1)
	exp := s.Schedule("agent-1", 25*time.Millisecond, func() {
		fired <- struct{}{}
	})
	if exp.IsZero() {
		t.Fatal("expected non-zero expiry time")
	}
	if got := s.Pending(); got != 1 {
		t.Fatalf("Pending() = %d, want 1", got)
	}

	select {
	case <-fired:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for scrub callback")
	}
	if got := s.Pending(); got != 0 {
		t.Fatalf("Pending() after fire = %d, want 0", got)
	}
}

func TestScrubSchedulerRescheduleCancelsPrevious(t *testing.T) {
	s := NewScrubScheduler()
	defer s.StopAll()

	var firstCalls, secondCalls atomic.Int32
	done := make(chan struct{}, 1)

	s.Schedule("agent-1", 30*time.Millisecond, func() {
		firstCalls.Add(1)
	})
	s.Schedule("agent-1", 60*time.Millisecond, func() {
		secondCalls.Add(1)
		done <- struct{}{}
	})

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for replacement timer")
	}
	if firstCalls.Load() != 0 {
		t.Fatalf("expected superseded timer not to fire, got %d", firstCalls.Load())
	}
	if secondCalls.Load() != 1 {
		t.Fatalf("expected replacement timer to fire once, got %d", secondCalls.Load())
	}
}

func TestScrubSchedulerCancelAndStopAll(t *testing.T) {
	s := NewScrubScheduler()

	var calls atomic.Int32
	s.Schedule("agent-a", 40*time.Millisecond, func() { calls.Add(1) })
	s.Schedule("agent-b", 40*time.Millisecond, func() { calls.Add(1) })

	if !s.Cancel("agent-a") {
		t.Fatal("expected Cancel(agent-a) to return true")
	}
	if s.Cancel("agent-a") {
		t.Fatal("expected second Cancel(agent-a) to return false")
	}
	s.StopAll()

	if exp := s.Schedule("agent-c", 10*time.Millisecond, func() { calls.Add(1) }); !exp.IsZero() {
		t.Fatal("expected Schedule after StopAll to return zero time")
	}
	time.Sleep(70 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("expected 0 callbacks after Cancel/StopAll, got %d", calls.Load())
	}
}
