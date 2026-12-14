// Package claimlog is a node's append-only list of every claim it has made or
// received. Nothing is edited or deleted; deciding which claims still count is
// the job of the rules package. A log is either in memory only (New) or backed
// by one append-only JSON-lines file (Open).
package claimlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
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
	file   *os.File // nil for an in-memory log
}

// New returns an empty in-memory log.
func New() *Log {
	return &Log{byID: map[string]struct{}{}, seen: clock.VC{}}
}

// Open loads the log stored at path (one claim per line) and appends every new
// claim to that file. The file is created if it doesn't exist. A last line
// without a newline is a write cut short by a crash: it is dropped from the
// file, because that claim was never reported as added.
func Open(path string) (*Log, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if i := bytes.LastIndexByte(data, '\n'); i < len(data)-1 {
		data = data[:i+1] // drop a partial last line (nothing if there is no newline at all)
		if err := os.Truncate(path, int64(len(data))); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	l := New()
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		var c claim.Claim
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		l.add(c)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	l.file, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Close closes the log's file. An in-memory log has nothing to close.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// Append adds c unless a claim with the same ID is already in the log. It
// reports whether c was added. Appending is idempotent, so gossip can resend
// claims freely. For a file-backed log, c is written to the file first; if
// that fails, c is not added and the error is returned.
func (l *Log) Append(c claim.Claim) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, dup := l.byID[c.ID]; dup {
		return false, nil
	}
	if l.file != nil {
		line, err := json.Marshal(c)
		if err != nil {
			return false, err
		}
		if _, err := l.file.Write(append(line, '\n')); err != nil {
			return false, fmt.Errorf("claimlog: write %s: %w", c.ID, err)
		}
	}
	l.add(c)
	return true, nil
}

// add stores c in memory. The caller holds the lock (or owns the log alone).
func (l *Log) add(c claim.Claim) {
	if _, dup := l.byID[c.ID]; dup {
		return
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
