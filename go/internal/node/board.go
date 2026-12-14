package node

import (
	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/rules"
)

// boardDecision is how a team reads the central status board (spec §4.8):
// the owner's newest entry on the item decides.
//
//	ready, about this version  → use
//	not_ready, this version    → hold
//	unknown, out of date (another version), expired, or no entry → wait
//
// The board's failures come from outside: an owner who forgot to update it
// (no entry, or an old one), or the board being down (offline switch).
func boardDecision(in rules.Input) rules.Result {
	var newest claim.Claim
	found := false
	for _, c := range in.Claims {
		if c.Item == in.Item && c.MadeBy == in.Owner && (!found || c.Seq() > newest.Seq()) {
			newest, found = c, true
		}
	}
	switch {
	case !found:
		return rules.Result{Decision: claim.Wait, Reason: "the owner has no entry on the board"}
	case newest.Expired(in.Now):
		return rules.Result{Decision: claim.Wait, Used: []string{newest.ID}, Reason: "the owner's entry has expired"}
	case newest.AboutVersion != in.Version:
		return rules.Result{Decision: claim.Wait, Used: []string{newest.ID}, Reason: "the owner's entry is about another version"}
	case newest.Status == claim.Ready:
		return rules.Result{Decision: claim.Use, Used: []string{newest.ID}, Reason: "the owner's entry says ready"}
	case newest.Status == claim.NotReady:
		return rules.Result{Decision: claim.Hold, Used: []string{newest.ID}, Reason: "the owner's entry says not ready"}
	default:
		return rules.Result{Decision: claim.Wait, Used: []string{newest.ID}, Reason: "the owner's entry says unknown"}
	}
}
