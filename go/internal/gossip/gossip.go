// Package gossip syncs claim logs between nodes with anti-entropy (spec §4.5):
// two nodes exchange what they have seen and send each other what's missing.
//
// A Replica is one node's state that gossip touches: its claim log and its
// vector clock. The same code runs over HTTP in the node and in memory in the
// simulator; only the Peer differs.
package gossip

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

// Message is what one node sends another in a sync, in either direction.
type Message struct {
	From   string        `json:"from"`
	Seen   clock.VC      `json:"seen"`             // the sender's claimlog.Seen()
	Claims []claim.Claim `json:"claims,omitempty"` // claims the receiver is missing
}

// Peer is another node, reached however the caller likes (HTTP, in memory).
type Peer interface {
	Sync(ctx context.Context, m Message) (Message, error)
}

// Replica is one node's claim log plus its vector clock.
//
// The clock is the merge of the clocks of every claim in the log, so a claim
// this node makes says it has seen everything its log holds (and, through
// those claims, everything their makers had seen).
type Replica struct {
	Name string
	Log  *claimlog.Log

	mu    sync.Mutex
	clock clock.VC
}

// NewReplica wraps a log (possibly reloaded from a file) and rebuilds the clock
// from it, so a restarted node continues its own counter where it stopped.
func NewReplica(name string, log *claimlog.Log) *Replica {
	vc := clock.VC{}
	for _, c := range log.All() {
		vc = vc.Merge(c.Clock)
	}
	return &Replica{Name: name, Log: log, clock: vc}
}

// Clock returns a copy of the replica's vector clock.
func (r *Replica) Clock() clock.VC {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.clock.Copy()
}

// Make records a new claim by this node: it ticks the clock and sets the
// claim's Clock, MadeBy and ID (cl-<name>-<counter>), checks it, then appends it.
func (r *Replica) Make(c claim.Claim) (claim.Claim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := r.clock.Tick(r.Name)
	c.Clock = next
	c.MadeBy = claim.NodeID("node:" + r.Name)
	c.ID = fmt.Sprintf("cl-%s-%d", r.Name, c.Seq())
	if c.DerivedFrom == nil {
		c.DerivedFrom = []string{}
	}
	if err := c.Validate(); err != nil {
		return claim.Claim{}, err
	}
	if _, err := r.Log.Append(c); err != nil {
		return claim.Claim{}, err
	}
	r.clock = next
	return c, nil
}

// Receive appends claims from another node and merges their clocks. Invalid
// claims are skipped and reported; the rest are still taken. It returns how
// many claims were new.
func (r *Replica) Receive(cs []claim.Claim) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var errs []error
	added := 0
	for _, c := range cs {
		if err := c.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("claim %s: %w", c.ID, err))
			continue
		}
		ok, err := r.Log.Append(c)
		if err != nil {
			return added, err // the log can't be written: stop
		}
		if ok {
			added++
			r.clock = r.clock.Merge(c.Clock)
		}
	}
	return added, errors.Join(errs...)
}

// Handle answers a peer's message (the receiving side of a sync): take the
// claims it sent, then reply with what it is missing and what we have seen.
func (r *Replica) Handle(m Message) (Message, error) {
	_, err := r.Receive(m.Claims)
	reply := Message{From: r.Name, Seen: r.Log.Seen(), Claims: r.Log.Missing(m.Seen)}
	return reply, err
}

// Stats counts the claims one round moved.
type Stats struct {
	Received int // new claims we got from the peer
	Sent     int // claims we sent the peer
}

// Round runs one anti-entropy round with a peer:
//
//  1. pull: send our Seen; the peer replies with what we're missing and its Seen
//  2. append those claims
//  3. push: send the claims the peer is missing (if any)
//
// Afterwards both logs hold the same claims, unless a message was lost.
func (r *Replica) Round(ctx context.Context, peer Peer) (Stats, error) {
	var st Stats
	reply, err := peer.Sync(ctx, Message{From: r.Name, Seen: r.Log.Seen()})
	if err != nil {
		return st, err
	}
	st.Received, err = r.Receive(reply.Claims)
	if err != nil {
		return st, err
	}
	missing := r.Log.Missing(reply.Seen)
	if len(missing) == 0 {
		return st, nil
	}
	if _, err := peer.Sync(ctx, Message{From: r.Name, Seen: r.Log.Seen(), Claims: missing}); err != nil {
		return st, err
	}
	st.Sent = len(missing)
	return st, nil
}

// Local is a Peer in the same process: the simulator and tests use it.
type Local struct{ R *Replica }

// Sync hands the message straight to the other replica.
func (l Local) Sync(_ context.Context, m Message) (Message, error) { return l.R.Handle(m) }
