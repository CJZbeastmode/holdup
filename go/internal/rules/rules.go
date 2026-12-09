// Package rules implements the decision rules R1–R5: plain functions from the
// claims a node holds to a decision (use, hold or wait). See docs/glossary.md
// ("Deciding") and docs/decisions.md (D11) for the exact semantics.
//
// Each rule builds on the previous one:
//
//	R1 simple majority     ready vs not_ready over unexpired claims; tie → wait
//	R2 not-ready blocks    any not_ready → hold; ≥ K ready → use; else wait
//	R3 newest only         R2 over each source's newest claim; old/expired → unknown
//	R4 copies count once   R3, claims resting on the same evidence count once
//	R5 owner's side        R4, and use only with a current ready from the owner's side
//
// Safety property (tested in safety_test.go): with R2–R5, once the owner's newest
// claim is a current not_ready, the decision is never use.
package rules

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
)

// Params are rule settings. The zero value is valid.
type Params struct {
	// K is how many independent ready votes R2–R5 need for use: claims for
	// R2/R3, evidence groups for R4/R5. Values below 1 mean 1.
	K int `json:"k,omitempty"`
	// OwnerSaidIsOwner makes R5 count owner_said claims (the owner told someone
	// directly) as the owner's side. Open question in docs/decisions.md.
	OwnerSaidIsOwner bool `json:"owner_said_is_owner,omitempty"`
}

func (p Params) k() int {
	if p.K < 1 {
		return 1
	}
	return p.K
}

// Input is everything a rule may look at.
type Input struct {
	Item    claim.Item
	Version string       // the code version the asking assistant sees
	Owner   claim.NodeID // the item's owner, from discovery
	Now     time.Time
	Claims  []claim.Claim // may include claims about other items; rules filter
	Params  Params
}

// Result is a rule's decision with what it was based on.
type Result struct {
	Decision claim.Decision
	Used     []string // ids of the claims that counted, sorted
	Reason   string
}

// Rule is a decision rule.
type Rule func(Input) Result

// Names lists the rules in order.
var Names = []string{"R1", "R2", "R3", "R4", "R5"}

// Get returns the rule with the given name (R1–R5).
func Get(name string) (Rule, bool) {
	switch name {
	case "R1":
		return R1, true
	case "R2":
		return R2, true
	case "R3":
		return R3, true
	case "R4":
		return R4, true
	case "R5":
		return R5, true
	}
	return nil, false
}

// R1 is the simple majority: count ready against not_ready over all unexpired
// claims, pick the larger, wait on a tie. Unsafe on purpose: it is the baseline
// that copied claims break.
func R1(in Input) Result {
	vs := unexpired(in)
	ready, notReady := tally(vs)
	switch {
	case len(ready) > len(notReady):
		return result(claim.Use, vs, "majority ready: %d ready vs %d not_ready", len(ready), len(notReady))
	case len(notReady) > len(ready):
		return result(claim.Hold, vs, "majority not_ready: %d not_ready vs %d ready", len(notReady), len(ready))
	}
	return result(claim.Wait, vs, "tie: %d ready vs %d not_ready", len(ready), len(notReady))
}

// R2: any unexpired not_ready blocks; otherwise use with at least K ready claims.
func R2(in Input) Result { return block(unexpired(in), in.Params.k(), "claims") }

// R3 is R2 over each source's newest claim only. A source's newest claim that is
// expired or about another version counts as unknown; older claims from the
// same source are superseded and never count, even if the newest has lapsed.
func R3(in Input) Result { return block(newestCurrent(in), in.Params.k(), "sources") }

// R4 is R3 with claims that rest on the same evidence counted once (see group).
func R4(in Input) Result { return block(grouped(in), in.Params.k(), "independent groups") }

// R5 is R4, and use only if a current ready claim comes from the owner's side.
func R5(in Input) Result {
	vs := grouped(in)
	ready, notReady := tally(vs)
	if len(notReady) > 0 {
		return result(claim.Hold, vs, "not_ready from %s blocks", sources(notReady))
	}
	if !slices.ContainsFunc(ready, func(v vote) bool { return v.ownerSide }) {
		return result(claim.Wait, vs, "no current ready claim from the owner's side")
	}
	if len(ready) < in.Params.k() {
		return result(claim.Wait, vs, "%d ready independent groups, need %d", len(ready), in.Params.k())
	}
	return result(claim.Use, vs, "owner's side ready; %d ready independent groups, none not_ready", len(ready))
}

// vote is one counted opinion: a claim (R1–R3) or an evidence group (R4–R5).
type vote struct {
	status    claim.Status
	ids       []string // claims behind the vote
	source    string   // for reasons: maker or group key
	ownerSide bool
}

func block(vs []vote, k int, unit string) Result {
	ready, notReady := tally(vs)
	switch {
	case len(notReady) > 0:
		return result(claim.Hold, vs, "not_ready from %s blocks", sources(notReady))
	case len(ready) >= k:
		return result(claim.Use, vs, "%d ready %s, none not_ready", len(ready), unit)
	}
	return result(claim.Wait, vs, "%d ready %s, need %d", len(ready), unit, k)
}

// forItem returns the claims about the input's item.
func forItem(in Input) []claim.Claim {
	var out []claim.Claim
	for _, c := range in.Claims {
		if c.Item == in.Item {
			out = append(out, c)
		}
	}
	return out
}

// unexpired: every unexpired claim about the item is its own vote (R1, R2).
// Several claims from one source, and claims about old versions, all count.
func unexpired(in Input) []vote {
	var vs []vote
	for _, c := range forItem(in) {
		if !c.Expired(in.Now) {
			vs = append(vs, voteFor(c, in))
		}
	}
	return vs
}

// newestCurrent: one vote per source (maker), from its newest claim by its own
// clock counter. Expired or other-version newest claims become unknown (R3+).
func newestCurrent(in Input) []vote {
	newest := map[claim.NodeID]claim.Claim{}
	for _, c := range forItem(in) {
		old, ok := newest[c.MadeBy]
		if !ok || c.Seq() > old.Seq() || (c.Seq() == old.Seq() && c.ID > old.ID) {
			newest[c.MadeBy] = c
		}
	}
	var vs []vote
	for _, c := range newest {
		v := voteFor(c, in)
		if c.Expired(in.Now) || c.AboutVersion != in.Version {
			v.status = claim.Unknown
		}
		vs = append(vs, v)
	}
	sortVotes(vs)
	return vs
}

// grouped merges R3's votes that rest on the same evidence (R4+):
//   - all visible signals (code, tests, ticket) are one group;
//   - each person's owner_chat or owner_said claims are their own group;
//   - a claim based_on another claim joins the group of the claim it repeats.
//
// A group votes not_ready if any member does, else ready if any member does.
// It is on the owner's side if any ready member is.
func grouped(in Input) []vote {
	all := forItem(in)
	byID := make(map[string]claim.Claim, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	groups := map[string]*vote{}
	var order []string
	for _, v := range newestCurrent(in) {
		if v.status == claim.Unknown {
			continue
		}
		key := groupKey(byID[v.ids[0]], byID)
		g, ok := groups[key]
		if !ok {
			g = &vote{status: v.status, source: key}
			groups[key] = g
			order = append(order, key)
		}
		g.ids = append(g.ids, v.ids...)
		if v.status == claim.NotReady {
			g.status = claim.NotReady
		}
		g.ownerSide = g.ownerSide || (v.ownerSide && v.status == claim.Ready)
	}
	vs := make([]vote, 0, len(order))
	for _, key := range order {
		vs = append(vs, *groups[key])
	}
	sortVotes(vs)
	return vs
}

// groupKey names the evidence a claim rests on. Claims with the same key are
// not independent.
func groupKey(c claim.Claim, byID map[string]claim.Claim) string {
	seen := map[string]bool{}
	for c.BasedOn == claim.FromClaim && len(c.DerivedFrom) > 0 {
		src := c.DerivedFrom[0]
		orig, ok := byID[src]
		if !ok || seen[src] {
			return "claim:" + src // original not in our log: group by its id
		}
		seen[src] = true
		c = orig
	}
	switch {
	case c.BasedOn.Visible():
		return "visible"
	case c.BasedOn == claim.FromClaim:
		return "claim:" + c.ID
	}
	return string(c.BasedOn) + ":" + c.MadeBy.Name()
}

func voteFor(c claim.Claim, in Input) vote {
	return vote{status: c.Status, ids: []string{c.ID}, source: c.MadeBy.Name(), ownerSide: ownerSide(c, in)}
}

// ownerSide: an owner_chat claim made by the owner's node, or (if enabled) an
// owner_said claim made by anyone the owner told directly.
func ownerSide(c claim.Claim, in Input) bool {
	switch c.BasedOn {
	case claim.OwnerChat:
		return c.MadeBy == in.Owner
	case claim.OwnerSaid:
		return in.Params.OwnerSaidIsOwner
	}
	return false
}

func tally(vs []vote) (ready, notReady []vote) {
	for _, v := range vs {
		switch v.status {
		case claim.Ready:
			ready = append(ready, v)
		case claim.NotReady:
			notReady = append(notReady, v)
		}
	}
	return ready, notReady
}

func sources(vs []vote) string {
	names := make([]string, len(vs))
	for i, v := range vs {
		names[i] = v.source
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func sortVotes(vs []vote) {
	sort.Slice(vs, func(i, j int) bool { return vs[i].source < vs[j].source })
}

// result builds a Result; Used lists the claims behind ready/not_ready votes.
func result(d claim.Decision, vs []vote, format string, args ...any) Result {
	var used []string
	for _, v := range vs {
		if v.status != claim.Unknown {
			used = append(used, v.ids...)
		}
	}
	sort.Strings(used)
	return Result{Decision: d, Used: used, Reason: fmt.Sprintf(format, args...)}
}
