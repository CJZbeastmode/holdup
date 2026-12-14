// Package faults holds a node's test-only fault switches (POST /admin/faults):
// take the node offline, drop sync messages, or delay them.
package faults

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

// Settings are the switches. The zero value means no faults.
type Settings struct {
	Offline  bool    `json:"offline"`   // refuse every request and stop gossiping (D9)
	DropRate float64 `json:"drop_rate"` // chance a sync (sent or received) is dropped
	DelayMS  int     `json:"delay_ms"`  // added delay before every sync
}

// Validate checks the ranges.
func (s Settings) Validate() error {
	if s.DropRate < 0 || s.DropRate > 1 {
		return fmt.Errorf("drop_rate = %v, must be in [0, 1]", s.DropRate)
	}
	if s.DelayMS < 0 {
		return fmt.Errorf("delay_ms = %v, must be >= 0", s.DelayMS)
	}
	return nil
}

// Switch holds the current settings; safe for concurrent use.
type Switch struct {
	mu  sync.Mutex
	s   Settings
	rng *rand.Rand
}

// New returns a switch with no faults. seed makes drops reproducible.
func New(seed uint64) *Switch {
	return &Switch{rng: rand.New(rand.NewPCG(seed, seed))}
}

// Get returns the current settings.
func (f *Switch) Get() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.s
}

// Set replaces the settings.
func (f *Switch) Set(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s = s
	return nil
}

// Offline reports whether the node is switched off.
func (f *Switch) Offline() bool { return f.Get().Offline }

// Drop reports whether this sync message should be lost.
func (f *Switch) Drop() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.s.DropRate > 0 && f.rng.Float64() < f.s.DropRate
}

// Delay waits for the configured delay, or until ctx is done.
func (f *Switch) Delay(ctx context.Context) error {
	d := time.Duration(f.Get().DelayMS) * time.Millisecond
	if d == 0 {
		return nil
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
