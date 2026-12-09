package rules

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

var now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

const item = claim.Item("flag:new_refund_flow")

// c builds a test claim. seq is the maker's own clock counter.
func c(id, maker string, seq uint64, status claim.Status, based claim.BasedOn, version string) claim.Claim {
	cl := claim.Claim{
		ID: id, Item: item, AboutVersion: version, Status: status, BasedOn: based,
		MadeBy: claim.NodeID("node:" + maker), Clock: clock.VC{maker: seq}, Published: claim.Push,
		MadeAt: now.Add(-24 * time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour),
	}
	if status == claim.NotReady {
		cl.ReasonType = claim.InProgress
	}
	return cl
}

func expired(cl claim.Claim) claim.Claim {
	cl.ExpiresAt = now.Add(-time.Hour)
	return cl
}

func derived(cl claim.Claim, from ...string) claim.Claim {
	cl.BasedOn = claim.FromClaim
	cl.DerivedFrom = from
	return cl
}

type want map[string]claim.Decision // rule name → decision

// Worked examples. Each shows where one rule fixes the previous rule's mistake,
// or where caution costs a wait. Mirrors scenarios/ where noted.
var examples = []struct {
	name    string
	truth   claim.Status // the scenario's true status, for reading the table
	owner   string
	version string
	params  Params
	claims  []claim.Claim
	want    want
}{
	{
		// scenarios/payouts-endpoint-copying-05: two copies of the code outvote the owner.
		name: "copies outvote the owner under R1", truth: claim.NotReady, owner: "nina", version: "v1",
		claims: []claim.Claim{
			c("cl-n1", "nina", 1, claim.NotReady, claim.OwnerChat, "v1"),
			c("cl-p1", "paul", 1, claim.Ready, claim.Code, "v1"),
			c("cl-q1", "quinn", 1, claim.Ready, claim.Code, "v1"),
		},
		want: want{"R1": claim.Use, "R2": claim.Hold, "R3": claim.Hold, "R4": claim.Hold, "R5": claim.Hold},
	},
	{
		// scenarios/dark-mode-flag-ready-02: everything agrees it's ready.
		name: "ready work is used", truth: claim.Ready, owner: "erin", version: "v1",
		claims: []claim.Claim{
			c("cl-e1", "erin", 1, claim.Ready, claim.OwnerChat, "v1"),
			c("cl-g1", "grace", 1, claim.Ready, claim.Code, "v1"),
		},
		want: want{"R1": claim.Use, "R2": claim.Use, "R3": claim.Use, "R4": claim.Use, "R5": claim.Use},
	},
	{
		// scenarios/search-config-outdated-03: the owner's not_ready is about an old
		// version. R2 still counts it (wrong hold); R3 treats it as unknown; R5 waits
		// because the owner's side says nothing current.
		name: "owner's claim is about an old version", truth: claim.Ready, owner: "henry", version: "v2",
		claims: []claim.Claim{
			c("cl-h1", "henry", 1, claim.NotReady, claim.OwnerChat, "v1"),
			c("cl-j1", "jack", 1, claim.Ready, claim.Code, "v2"),
		},
		want: want{"R1": claim.Wait, "R2": claim.Hold, "R3": claim.Use, "R4": claim.Use, "R5": claim.Wait},
	},
	{
		// The owner changed their mind: a newer ready supersedes the older not_ready.
		// R1 and R2 still count the old claim; R3+ only the newest per source.
		name: "newer owner claim supersedes older", truth: claim.Ready, owner: "alice", version: "v1",
		claims: []claim.Claim{
			c("cl-a1", "alice", 1, claim.NotReady, claim.OwnerChat, "v1"),
			c("cl-a2", "alice", 2, claim.Ready, claim.OwnerChat, "v1"),
		},
		want: want{"R1": claim.Wait, "R2": claim.Hold, "R3": claim.Use, "R4": claim.Use, "R5": claim.Use},
	},
	{
		// scenarios/refund-flag-clear-01 with a missed trigger: the owner never
		// published anything. Only R5 refuses to go ahead on visible signals alone.
		name: "owner silent, visible signals say ready", truth: claim.NotReady, owner: "alice", version: "v1",
		claims: []claim.Claim{
			c("cl-c1", "carol", 1, claim.Ready, claim.Code, "v1"),
			c("cl-b1", "bob", 1, claim.Ready, claim.Tests, "v1"),
		},
		want: want{"R1": claim.Use, "R2": claim.Use, "R3": claim.Use, "R4": claim.Use, "R5": claim.Wait},
	},
	{
		// The owner's not_ready lapsed during their absence (D9, D10: no renewal
		// while offline). R2–R4 lose the block and go ahead; R5 waits.
		name: "owner's not_ready expired", truth: claim.NotReady, owner: "alice", version: "v1",
		claims: []claim.Claim{
			expired(c("cl-a1", "alice", 1, claim.NotReady, claim.OwnerChat, "v1")),
			c("cl-c1", "carol", 1, claim.Ready, claim.Code, "v1"),
		},
		want: want{"R1": claim.Use, "R2": claim.Use, "R3": claim.Use, "R4": claim.Use, "R5": claim.Wait},
	},
	{
		// An expired newest claim must not bring back the older one it superseded.
		name: "expired newest claim does not resurrect the older one", truth: claim.NotReady, owner: "alice", version: "v1",
		claims: []claim.Claim{
			c("cl-a1", "alice", 1, claim.Ready, claim.OwnerChat, "v1"),
			expired(c("cl-a2", "alice", 2, claim.NotReady, claim.OwnerChat, "v1")),
		},
		want: want{"R1": claim.Use, "R2": claim.Use, "R3": claim.Wait, "R4": claim.Wait, "R5": claim.Wait},
	},
	{
		// scenarios/invoices-table-spread-04: the owner's own chat is older than what
		// a teammate was told. Any not_ready blocks from R2 on.
		name: "teammate knows newer not_ready", truth: claim.NotReady, owner: "kim", version: "v1",
		claims: []claim.Claim{
			c("cl-k1", "kim", 1, claim.Ready, claim.OwnerChat, "v1"),
			c("cl-l1", "leo", 1, claim.NotReady, claim.OwnerSaid, "v1"),
		},
		want: want{"R1": claim.Wait, "R2": claim.Hold, "R3": claim.Hold, "R4": claim.Hold, "R5": claim.Hold},
	},
	{
		// A relay of the owner's claim is not a second independent vote.
		name: "relayed claim counts once under R4", truth: claim.Ready, owner: "alice", version: "v1",
		params: Params{K: 2},
		claims: []claim.Claim{
			c("cl-a1", "alice", 1, claim.Ready, claim.OwnerChat, "v1"),
			derived(c("cl-c1", "carol", 1, claim.Ready, "", "v1"), "cl-a1"),
		},
		want: want{"R1": claim.Use, "R2": claim.Use, "R3": claim.Use, "R4": claim.Wait, "R5": claim.Wait},
	},
}

func TestExamples(t *testing.T) {
	for _, ex := range examples {
		t.Run(ex.name, func(t *testing.T) {
			in := Input{Item: item, Version: ex.version, Owner: claim.NodeID("node:" + ex.owner), Now: now, Claims: ex.claims, Params: ex.params}
			for _, name := range Names {
				rule, _ := Get(name)
				got := rule(in)
				if got.Decision != ex.want[name] {
					t.Errorf("%s = %s (%s), want %s [true status: %s]", name, got.Decision, got.Reason, ex.want[name], ex.truth)
				}
			}
		})
	}
}

// Known limitation (open question in docs/decisions.md, "Stale relays"): a
// relay of the owner's older not_ready still blocks after the owner says ready.
// This test pins the current behavior; change it together with D11.
func TestStaleRelayHolds(t *testing.T) {
	claims := []claim.Claim{
		c("cl-a1", "alice", 1, claim.NotReady, claim.OwnerChat, "v1"),
		derived(c("cl-c1", "carol", 1, claim.NotReady, "", "v1"), "cl-a1"),
		c("cl-a2", "alice", 2, claim.Ready, claim.OwnerChat, "v1"),
	}
	in := Input{Item: item, Version: "v1", Owner: "node:alice", Now: now, Claims: claims}
	for _, name := range []string{"R3", "R4", "R5"} {
		rule, _ := Get(name)
		if got := rule(in); got.Decision != claim.Hold {
			t.Errorf("%s = %s (%s), want hold (current, known-limited behavior)", name, got.Decision, got.Reason)
		}
	}
}

func TestOwnerSaidAsOwnersSide(t *testing.T) {
	// Only a teammate's owner_said says ready; the owner's own node said nothing.
	claims := []claim.Claim{c("cl-l1", "leo", 1, claim.Ready, claim.OwnerSaid, "v1")}
	in := Input{Item: item, Version: "v1", Owner: "node:kim", Now: now, Claims: claims}

	if got := R5(in); got.Decision != claim.Wait {
		t.Errorf("default: R5 = %s, want wait (owner_said is not the owner's side)", got.Decision)
	}
	in.Params.OwnerSaidIsOwner = true
	if got := R5(in); got.Decision != claim.Use {
		t.Errorf("OwnerSaidIsOwner: R5 = %s, want use", got.Decision)
	}
}

func TestOwnerChatFromNonOwnerIsNotOwnersSide(t *testing.T) {
	claims := []claim.Claim{c("cl-x1", "mallory", 1, claim.Ready, claim.OwnerChat, "v1")}
	in := Input{Item: item, Version: "v1", Owner: "node:alice", Now: now, Claims: claims}
	if got := R5(in); got.Decision != claim.Wait {
		t.Errorf("R5 = %s, want wait: only the owner's node speaks for the owner's chat", got.Decision)
	}
}

func TestK(t *testing.T) {
	claims := []claim.Claim{
		c("cl-a1", "alice", 1, claim.Ready, claim.OwnerChat, "v1"),
		c("cl-c1", "carol", 1, claim.Ready, claim.Code, "v1"),
		c("cl-d1", "dave", 1, claim.Ready, claim.Code, "v1"),
	}
	in := Input{Item: item, Version: "v1", Owner: "node:alice", Now: now, Claims: claims, Params: Params{K: 3}}
	// Three ready claims from three sources, but only two independent groups
	// (owner_chat:alice and visible).
	for name, d := range (want{"R2": claim.Use, "R3": claim.Use, "R4": claim.Wait, "R5": claim.Wait}) {
		rule, _ := Get(name)
		if got := rule(in); got.Decision != d {
			t.Errorf("K=3: %s = %s (%s), want %s", name, got.Decision, got.Reason, d)
		}
	}
	in.Params.K = 2
	if got := R5(in); got.Decision != claim.Use {
		t.Errorf("K=2: R5 = %s, want use", got.Decision)
	}
}

func TestIgnoresOtherItems(t *testing.T) {
	other := c("cl-o1", "alice", 1, claim.NotReady, claim.OwnerChat, "v1")
	other.Item = "flag:something_else"
	claims := []claim.Claim{other, c("cl-a2", "alice", 2, claim.Ready, claim.OwnerChat, "v1")}
	in := Input{Item: item, Version: "v1", Owner: "node:alice", Now: now, Claims: claims}
	for _, name := range Names {
		rule, _ := Get(name)
		if got := rule(in); got.Decision != claim.Use {
			t.Errorf("%s = %s, want use: a not_ready about another item must not count", name, got.Decision)
		}
	}
}

func TestNoClaims(t *testing.T) {
	in := Input{Item: item, Version: "v1", Owner: "node:alice", Now: now}
	for _, name := range Names {
		rule, _ := Get(name)
		if got := rule(in); got.Decision != claim.Wait {
			t.Errorf("%s with no claims = %s, want wait", name, got.Decision)
		}
	}
}

func TestResultUsedAndReason(t *testing.T) {
	ex := examples[0] // copies outvote the owner
	in := Input{Item: item, Version: ex.version, Owner: "node:nina", Now: now, Claims: ex.claims}
	got := R4(in)
	if !slices.Equal(got.Used, []string{"cl-n1", "cl-p1", "cl-q1"}) {
		t.Errorf("Used = %v", got.Used)
	}
	if !strings.Contains(got.Reason, "owner_chat:nina") {
		t.Errorf("Reason should name the blocking group: %q", got.Reason)
	}
}

func TestGet(t *testing.T) {
	for _, name := range Names {
		if _, ok := Get(name); !ok {
			t.Errorf("Get(%q) not found", name)
		}
	}
	if _, ok := Get("R6"); ok {
		t.Error("Get(R6) should not exist")
	}
}
