package claimlog

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

func appendOK(t *testing.T, l *Log, c claim.Claim) {
	t.Helper()
	if _, err := l.Append(c); err != nil {
		t.Fatal(err)
	}
}

func closeOK(t *testing.T, l *Log) {
	t.Helper()
	if err := l.Close(); err != nil {
		t.Error(err)
	}
}

func mk(id string, item claim.Item, maker string, seq uint64) claim.Claim {
	return claim.Claim{ID: id, Item: item, MadeBy: claim.NodeID("node:" + maker), Clock: clock.VC{maker: seq}}
}

func TestAppendIsIdempotent(t *testing.T) {
	l := New()
	c := mk("cl-1", "flag:x", "alice", 1)
	if added, _ := l.Append(c); !added {
		t.Fatal("first append should add")
	}
	if added, _ := l.Append(c); added {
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
	appendOK(t, l, c)
	c.Clock["alice"] = 99
	c.DerivedFrom[0] = "changed"
	got := l.All()[0]
	if got.Clock["alice"] != 1 || got.DerivedFrom[0] != "cl-0" {
		t.Errorf("log entry changed after append: %+v", got)
	}
}

func TestForItemAndSeen(t *testing.T) {
	l := New()
	appendOK(t, l, mk("cl-1", "flag:x", "alice", 1))
	appendOK(t, l, mk("cl-2", "flag:y", "bob", 3))
	appendOK(t, l, mk("cl-3", "flag:x", "alice", 2))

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
	appendOK(t, l, claim.Claim{ID: "cl-c1", Item: "flag:x", MadeBy: "node:carol", Clock: clock.VC{"alice": 2, "carol": 1}})
	if seen := l.Seen(); seen["alice"] != 0 || seen["carol"] != 1 {
		t.Fatalf("Seen = %v, want only carol:1", seen)
	}

	peer := New()
	appendOK(t, peer, mk("cl-a1", "flag:x", "alice", 1))
	appendOK(t, peer, mk("cl-a2", "flag:x", "alice", 2))
	if got := len(peer.Missing(l.Seen())); got != 2 {
		t.Errorf("peer should send both of Alice's claims, sends %d", got)
	}
}

func TestMissing(t *testing.T) {
	l := New()
	appendOK(t, l, mk("cl-a1", "flag:x", "alice", 1))
	appendOK(t, l, mk("cl-a2", "flag:x", "alice", 2))
	appendOK(t, l, mk("cl-b1", "flag:x", "bob", 1))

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
	appendOK(t, other, mk("cl-c1", "flag:x", "carol", 1))
	for _, c := range l.Missing(other.Seen()) {
		appendOK(t, other, c)
	}
	for _, c := range other.Missing(l.Seen()) {
		appendOK(t, l, c)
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
			if _, err := l.Append(mk("cl-x", "flag:x", "alice", 1)); err != nil { // same id from every goroutine
				t.Error(err) // t.Fatal must not be called from a goroutine
			}
			_ = l.ForItem("flag:x")
		}()
	}
	wg.Wait()
	if l.Len() != 1 {
		t.Errorf("len = %d, want 1", l.Len())
	}
}

// full returns a claim that survives a JSON round trip unchanged.
func full(id, maker string, seq uint64) claim.Claim {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return claim.Claim{
		ID: id, Item: "flag:x", AboutVersion: "v1", Status: claim.Ready, BasedOn: claim.Code,
		DerivedFrom: []string{}, MadeBy: claim.NodeID("node:" + maker), Clock: clock.VC{maker: seq},
		Published: claim.Push, MadeAt: t0, ExpiresAt: t0.Add(time.Hour),
	}
}

func TestOpenReloadsWhatWasAppended(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claims.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []claim.Claim{full("cl-a1", "alice", 1), full("cl-a2", "alice", 2), full("cl-a1", "alice", 1)} {
		if _, err := l.Append(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOK(t, again)
	if again.Len() != 2 || again.Seen()["alice"] != 2 {
		t.Fatalf("reloaded len=%d seen=%v, want 2 claims up to alice:2", again.Len(), again.Seen())
	}
	if got := again.All()[1]; !got.ExpiresAt.Equal(full("", "", 0).ExpiresAt) || got.Status != claim.Ready {
		t.Errorf("claim changed on reload: %+v", got)
	}
	// Appending after a reload adds to the same file.
	if _, err := again.Append(full("cl-b1", "bob", 1)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != 3 {
		t.Errorf("file has %d lines, want 3 (duplicates are not written)", n)
	}
}

func TestOpenDropsAPartialLastLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claims.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	appendOK(t, l, full("cl-a1", "alice", 1))
	closeOK(t, l)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":"cl-a2","item":`); err != nil { // a crash in the middle of a write
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatalf("a cut-off last line should be dropped, got %v", err)
	}
	defer closeOK(t, again)
	if again.Len() != 1 {
		t.Fatalf("len=%d, want 1", again.Len())
	}
	appendOK(t, again, full("cl-a2", "alice", 2))
	if reread, err := Open(path); err != nil || reread.Len() != 2 {
		t.Fatalf("after a new append: len=%v err=%v, want 2 and no error", reread.Len(), err)
	}
}

func TestOpenRejectsACorruptLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claims.jsonl")
	if err := os.WriteFile(path, []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), ":1:") {
		t.Fatalf("want an error naming line 1, got %v", err)
	}
}
