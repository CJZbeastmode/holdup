package rules

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

// randomClaims builds a random claim set about item at version "v2" from the
// owner "alice" and three others. Claims vary in status, evidence, version,
// expiry, and may repeat each other.
func randomClaims(r *rand.Rand) []claim.Claim {
	makers := []string{"alice", "carol", "dave", "leo"}
	statuses := []claim.Status{claim.Ready, claim.NotReady, claim.Unknown}
	evidence := []claim.BasedOn{claim.OwnerSaid, claim.Code, claim.Tests, claim.Ticket, claim.FromClaim}
	seq := map[string]uint64{}
	var out []claim.Claim
	for i := range 1 + r.IntN(8) {
		maker := makers[r.IntN(len(makers))]
		seq[maker]++
		based := evidence[r.IntN(len(evidence))]
		if maker == "alice" && r.IntN(2) == 0 {
			based = claim.OwnerChat
		}
		cl := claim.Claim{
			ID: fmt.Sprintf("cl-%d", i), Item: item, AboutVersion: []string{"v1", "v2"}[r.IntN(2)],
			Status: statuses[r.IntN(len(statuses))], BasedOn: based,
			MadeBy: claim.NodeID("node:" + maker), Clock: clock.VC{maker: seq[maker]},
			MadeAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(time.Duration(r.IntN(5)-2) * 24 * time.Hour),
		}
		if based == claim.FromClaim {
			if len(out) == 0 {
				cl.BasedOn = claim.Code
			} else {
				cl.DerivedFrom = []string{out[r.IntN(len(out))].ID}
			}
		}
		out = append(out, cl)
	}
	return out
}

// ownerNewest returns the owner's newest claim (by its own counter), if any.
func ownerNewest(claims []claim.Claim, owner claim.NodeID) (claim.Claim, bool) {
	var best claim.Claim
	found := false
	for _, cl := range claims {
		if cl.MadeBy == owner && cl.Item == item && (!found || cl.Seq() > best.Seq()) {
			best, found = cl, true
		}
	}
	return best, found
}

// TestSafetyProperty checks the safety property on many random claim sets:
// with R2–R5, if the owner's newest claim is a current not_ready (unexpired,
// about the asker's version), the decision is never use. R1 is expected to
// violate it, which shows the random sets are not trivially safe.
func TestSafetyProperty(t *testing.T) {
	const trials = 60000
	r := rand.New(rand.NewPCG(1, 2)) // fixed seed: failures are reproducible
	owner := claim.NodeID("node:alice")
	checked, r1Violations := 0, 0

	for trial := range trials {
		claims := randomClaims(r)
		newest, ok := ownerNewest(claims, owner)
		if !ok || newest.Status != claim.NotReady || newest.BasedOn != claim.OwnerChat ||
			newest.Expired(now) || newest.AboutVersion != "v2" {
			continue
		}
		checked++
		for _, k := range []int{1, 2, 3} {
			for _, ownerSaid := range []bool{false, true} {
				in := Input{Item: item, Version: "v2", Owner: owner, Now: now, Claims: claims,
					Params: Params{K: k, OwnerSaidIsOwner: ownerSaid}}
				for _, name := range Names[1:] {
					rule, _ := Get(name)
					if got := rule(in); got.Decision == claim.Use {
						t.Fatalf("trial %d: %s decided use although the owner's newest claim is a current not_ready\nparams %+v\nreason %s\nclaims %+v",
							trial, name, in.Params, got.Reason, claims)
					}
				}
				if R1(in).Decision == claim.Use {
					r1Violations++
				}
			}
		}
	}
	if checked < 1000 {
		t.Fatalf("only %d of %d random sets met the precondition; generator needs tuning", checked, trials)
	}
	if r1Violations == 0 {
		t.Error("R1 never violated safety: the random claim sets are too easy")
	}
	t.Logf("checked %d claim sets; R1 went ahead wrongly in %d (rule, params) runs", checked, r1Violations)
}

// TestDeterministic: the same input always gives the same result, whatever
// order the claims arrive in (map iteration must not leak into decisions).
func TestDeterministic(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 2000 {
		claims := randomClaims(r)
		shuffled := append([]claim.Claim(nil), claims...)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		for _, name := range Names {
			rule, _ := Get(name)
			a := rule(Input{Item: item, Version: "v2", Owner: "node:alice", Now: now, Claims: claims})
			b := rule(Input{Item: item, Version: "v2", Owner: "node:alice", Now: now, Claims: shuffled})
			if a.Decision != b.Decision || a.Reason != b.Reason || fmt.Sprint(a.Used) != fmt.Sprint(b.Used) {
				t.Fatalf("%s depends on claim order:\n%+v\n%+v", name, a, b)
			}
		}
	}
}
