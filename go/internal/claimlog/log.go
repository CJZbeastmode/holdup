// Package claimlog is a node's append-only list of every claim it has made or
// received. Nothing is edited or deleted; deciding which claims still count is
// the job of the rules package. Persistence to a file comes in phase 2.
package claimlog

import (
	"sync"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

// Log is safe for concurrent use.
type Log struct {
	mu     sync.RWMutex
	claims []claim.Claim
	byID   map[string]struct{}
	seen   clock.VC // per maker: highest Seq of that maker's claims in this log
}

// New returns an empty log.
func New() *Log {
	return &Log{byID: map[string]struct{}{}, seen: clock.VC{}}
}

// Append adds c unless a claim with the same ID is already in the log. It
// reports whether c was added. Appending is idempotent, so gossip can resend
// claims freely.
func (l *Log) Append(c claim.Claim) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, dup := l.byID[c.ID]; dup {
		return false
	}
	c.Clock = c.Clock.Copy()
	c.DerivedFrom = append([]string(nil), c.DerivedFrom...)
	l.claims = append(l.claims, c)
	l.byID[c.ID] = struct{}{}
	// Only the maker's own counter: another node's entry in c.Clock says the
	// maker had seen those claims, not that this log holds them.
	if maker := c.MadeBy.Name(); c.Seq() > l.seen[maker] {
		l.seen[maker] = c.Seq()
	}
	return true
}

// Len returns the number of claims in the log.
func (l *Log) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.claims)
}

// Has reports whether a claim with this ID is in the log.
func (l *Log) Has(id string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.byID[id]
	return ok
}

// All returns every claim in append order.
func (l *Log) All() []claim.Claim {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]claim.Claim(nil), l.claims...)
}

// ForItem returns every claim about item, in append order.
func (l *Log) ForItem(item claim.Item) []claim.Claim {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []claim.Claim
	for _, c := range l.claims {
		if c.Item == item {
			out = append(out, c)
		}
	}
	return out
}

// Seen returns, for each maker, the highest Seq among that maker's claims in
// the log. Gossip sends it to a peer to ask for what's missing.
//
// Assumption: a log holds a maker's claims without gaps (if it has Alice's
// claim 3 it also has 1 and 2). Gossip keeps this true as long as each sync
// delivers all of Missing. If the simulator drops single claims inside a sync,
// gaps can appear and Missing won't repair them.
func (l *Log) Seen() clock.VC {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.seen.Copy()
}

// Missing returns the claims a peer whose log has seen `peer` doesn't have yet:
// those whose maker's counter is above the peer's counter for that maker.
func (l *Log) Missing(peer clock.VC) []claim.Claim {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []claim.Claim
	for _, c := range l.claims {
		if c.Seq() > peer[c.MadeBy.Name()] {
			out = append(out, c)
		}
	}
	return out
}
