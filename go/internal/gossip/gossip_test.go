package gossip

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// answer is the part of a claim the assistant gives; Make fills in the rest.
func answer(status claim.Status) claim.Claim {
	c := claim.Claim{
		Item: "flag:x", AboutVersion: "v1", Status: status, BasedOn: claim.OwnerChat,
		Published: claim.Push, Trigger: claim.StatusChange, MadeAt: t0, ExpiresAt: t0.Add(time.Hour),
	}
	if status == claim.NotReady {
		c.ReasonType = claim.InProgress
	}
	return c
}

func replica(name string) *Replica { return NewReplica(name, claimlog.New()) }

func mustMake(t *testing.T, r *Replica, status claim.Status) claim.Claim {
	t.Helper()
	c, err := r.Make(answer(status))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustRound(t *testing.T, a, b *Replica) Stats {
	t.Helper()
	st, err := a.Round(context.Background(), Local{R: b})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestMakeFillsIDClockAndMaker(t *testing.T) {
	alice := replica("alice")
	c1 := mustMake(t, alice, claim.NotReady)
	c2 := mustMake(t, alice, claim.Ready)
	if c1.ID != "cl-alice-1" || c2.ID != "cl-alice-2" || c2.MadeBy != "node:alice" {
		t.Fatalf("got %s, %s by %s", c1.ID, c2.ID, c2.MadeBy)
	}
	if c2.Clock["alice"] != 2 || alice.Log.Len() != 2 {
		t.Errorf("clock %v, log len %d", c2.Clock, alice.Log.Len())
	}
}

func TestMakeRejectsAnInvalidClaim(t *testing.T) {
	alice := replica("alice")
	bad := answer(claim.NotReady)
	bad.ReasonType = "" // not_ready needs a reason type
	if _, err := alice.Make(bad); err == nil {
		t.Fatal("want an error")
	}
	if alice.Log.Len() != 0 || alice.Clock()["alice"] != 0 {
		t.Error("an invalid claim must not be stored or tick the clock")
	}
}

func TestRoundSyncsBothWays(t *testing.T) {
	alice, bob := replica("alice"), replica("bob")
	mustMake(t, alice, claim.NotReady)
	mustMake(t, alice, claim.NotReady)
	mustMake(t, bob, claim.Ready)

	st := mustRound(t, alice, bob)
	if st.Received != 1 || st.Sent != 2 {
		t.Errorf("stats %+v, want received 1, sent 2", st)
	}
	if alice.Log.Len() != 3 || bob.Log.Len() != 3 {
		t.Fatalf("lens %d, %d, want 3 each", alice.Log.Len(), bob.Log.Len())
	}
	if again := mustRound(t, bob, alice); again != (Stats{}) {
		t.Errorf("second round moved claims: %+v", again)
	}
}

func TestClaimsCarryWhatTheMakerHadSeen(t *testing.T) {
	alice, bob := replica("alice"), replica("bob")
	a := mustMake(t, alice, claim.NotReady)
	mustRound(t, bob, alice)
	b := mustMake(t, bob, claim.Ready)
	if clock.Compare(a.Clock, b.Clock) != clock.Before {
		t.Errorf("bob's claim %v should come after alice's %v", b.Clock, a.Clock)
	}
}

func TestReceiveSkipsInvalidClaims(t *testing.T) {
	alice, bob := replica("alice"), replica("bob")
	good := mustMake(t, alice, claim.Ready)
	bad := good
	bad.ID, bad.Status = "cl-alice-99", "maybe"
	n, err := bob.Receive([]claim.Claim{bad, good})
	if n != 1 || err == nil || !bob.Log.Has(good.ID) || bob.Log.Has(bad.ID) {
		t.Fatalf("n=%d err=%v: want the good claim taken and an error for the bad one", n, err)
	}
}

// A node restarted from its file continues its own counter: no reused ids.
func TestRestartContinuesTheCounter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alice.jsonl")
	log, err := claimlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustMake(t, NewReplica("alice", log), claim.NotReady)
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}

	log, err = claimlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	if c := mustMake(t, NewReplica("alice", log), claim.Ready); c.ID != "cl-alice-2" {
		t.Fatalf("after restart got %s, want cl-alice-2", c.ID)
	}
}

// Convergence (spec §4.5): a claim held by one online node reaches every online
// node after enough random rounds, even when the maker goes offline at once.
func TestConvergenceWithOwnerOffline(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	nodes := make([]*Replica, 12)
	for i := range nodes {
		nodes[i] = replica(fmt.Sprintf("n%d", i))
	}
	owner := nodes[0]
	c := mustMake(t, owner, claim.NotReady)
	mustRound(t, nodes[1], owner) // one other node gets it, then the owner goes offline
	online := nodes[1:]

	for round := 1; round <= 20; round++ {
		for _, n := range online {
			peer := online[r.IntN(len(online))]
			if peer != n {
				mustRound(t, n, peer)
			}
		}
		all := true
		for _, n := range online {
			all = all && n.Log.Has(c.ID)
		}
		if all {
			t.Logf("all %d online nodes hold the claim after %d rounds", len(online), round)
			return
		}
	}
	t.Fatal("the claim did not reach every online node in 20 rounds")
}

// Rounds, claims and reads at the same time (run with -race).
func TestConcurrentUse(t *testing.T) {
	a, b := replica("a"), replica("b")
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			self, other := a, b
			if i%2 == 1 {
				self, other = b, a
			}
			for range 25 {
				if _, err := self.Make(answer(claim.Ready)); err != nil {
					t.Error(err) // t.Fatal must not be called from a goroutine
					return
				}
				if _, err := self.Round(ctx, Local{R: other}); err != nil {
					t.Error(err)
					return
				}
				_ = self.Clock()
			}
		}()
	}
	wg.Wait()
	mustRound(t, a, b)
	if a.Log.Len() != 100 || b.Log.Len() != 100 {
		t.Fatalf("lens %d, %d, want 100 each", a.Log.Len(), b.Log.Len())
	}
}
