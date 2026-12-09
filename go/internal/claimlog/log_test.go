package claimlog

import (
	"sync"
	"testing"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

func mk(id string, item claim.Item, maker string, seq uint64) claim.Claim {
	return claim.Claim{ID: id, Item: item, MadeBy: claim.NodeID("node:" + maker), Clock: clock.VC{maker: seq}}
}

func TestAppendIsIdempotent(t *testing.T) {
	l := New()
	c := mk("cl-1", "flag:x", "alice", 1)
	if !l.Append(c) {
		t.Fatal("first append should add")
	}
	if l.Append(c) {
		t.Fatal("second append of the same id should be ignored")
	}
	if l.Len() != 1 || !l.Has("cl-1") {
		t.Fatalf("len=%d has=%v", l.Len(), l.Has("cl-1"))
	}
}

func TestAppendCopiesMutableFields(t *testing.T) {
	l := New()
	c := mk("cl-1", "flag:x", "alice", 1)
	c.DerivedFrom = []string{"cl-0"}
	l.Append(c)
	c.Clock["alice"] = 99
	c.DerivedFrom[0] = "changed"
	got := l.All()[0]
	if got.Clock["alice"] != 1 || got.DerivedFrom[0] != "cl-0" {
		t.Errorf("log entry changed after append: %+v", got)
	}
}

func TestForItemAndSeen(t *testing.T) {
	l := New()
	l.Append(mk("cl-1", "flag:x", "alice", 1))
	l.Append(mk("cl-2", "flag:y", "bob", 3))
	l.Append(mk("cl-3", "flag:x", "alice", 2))

	x := l.ForItem("flag:x")
	if len(x) != 2 || x[0].ID != "cl-1" || x[1].ID != "cl-3" {
		t.Errorf("ForItem(flag:x) = %v", x)
	}
	if seen := l.Seen(); seen["alice"] != 2 || seen["bob"] != 3 {
		t.Errorf("Seen = %v, want alice:2 bob:3", seen)
	}
}

// A claim's clock says what its maker had seen, not what this log holds.
// Regression: Seen used to merge whole claim clocks, so a log holding only
// Carol's claim {alice:2, carol:1} claimed to have Alice's claims too, and a
// peer would never send them.
func TestSeenCountsOnlyMakersOwnClaims(t *testing.T) {
	l := New()
	l.Append(claim.Claim{ID: "cl-c1", Item: "flag:x", MadeBy: "node:carol", Clock: clock.VC{"alice": 2, "carol": 1}})
	if seen := l.Seen(); seen["alice"] != 0 || seen["carol"] != 1 {
		t.Fatalf("Seen = %v, want only carol:1", seen)
	}

	peer := New()
	peer.Append(mk("cl-a1", "flag:x", "alice", 1))
	peer.Append(mk("cl-a2", "flag:x", "alice", 2))
	if got := len(peer.Missing(l.Seen())); got != 2 {
		t.Errorf("peer should send both of Alice's claims, sends %d", got)
	}
}

func TestMissing(t *testing.T) {
	l := New()
	l.Append(mk("cl-a1", "flag:x", "alice", 1))
	l.Append(mk("cl-a2", "flag:x", "alice", 2))
	l.Append(mk("cl-b1", "flag:x", "bob", 1))

	got := l.Missing(clock.VC{"alice": 1})
	ids := map[string]bool{}
	for _, c := range got {
		ids[c.ID] = true
	}
	if len(got) != 2 || !ids["cl-a2"] || !ids["cl-b1"] {
		t.Errorf("Missing = %v, want cl-a2 and cl-b1", got)
	}

	// Two logs that swap their missing claims end up with the same claims.
	other := New()
	other.Append(mk("cl-c1", "flag:x", "carol", 1))
	for _, c := range l.Missing(other.Seen()) {
		other.Append(c)
	}
	for _, c := range other.Missing(l.Seen()) {
		l.Append(c)
	}
	if l.Len() != 4 || other.Len() != 4 {
		t.Errorf("after sync: %d and %d claims, want 4 and 4", l.Len(), other.Len())
	}
}

func TestConcurrentAppend(t *testing.T) {
	l := New()
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.Append(mk("cl-x", "flag:x", "alice", 1)) // same id from every goroutine
			_ = l.ForItem("flag:x")
		}()
	}
	wg.Wait()
	if l.Len() != 1 {
		t.Errorf("len = %d, want 1", l.Len())
	}
}
