package sim

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/gossip"
	"github.com/CJZbeastmode/holdup/go/internal/rules"
)

const (
	item  = claim.Item("flag:sim_item")
	owner = claim.NodeID("node:owner")
	asker = claim.NodeID("node:asker")
)

// t0 is simulated time zero: the moment the item is merged.
var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(h float64) time.Time { return t0.Add(time.Duration(h * float64(time.Hour))) }

// OwnerFault is how the owner's assistant read the chat in one trial.
type OwnerFault string

const (
	FaultCorrect OwnerFault = "correct"
	FaultSilent  OwnerFault = "silent"
	FaultUnknown OwnerFault = "unknown"
	FaultWrong   OwnerFault = "wrong"
	FaultStale   OwnerFault = "stale"
)

// The five approaches compared in SQ3 (decision schema, `approach`).
const (
	VisibleOnly = "visible_only" // visible signals only (code, tests, ticket)
	Board       = "board"        // the central status board
	WaitOwner   = "wait_owner"   // wait until the owner is back
	OwnerOnly   = "owner_only"   // ask only the owner's assistant (pull)
	Protocol    = "protocol"     // gossip + a decision rule (R1–R5)
)

// Approaches lists every approach, in a fixed order.
var Approaches = []string{VisibleOnly, Board, WaitOwner, OwnerOnly, Protocol}

// RuleRun selects one rule with one set of parameters to evaluate.
type RuleRun struct {
	Rule   string
	Params rules.Params
}

// Plan is what to decide in every trial: the approaches, and for the protocol
// the rule runs.
type Plan struct {
	Approaches []string
	Rules      []RuleRun
}

// Decision is what one approach (and for the protocol, one rule run) decided
// for one asker in one trial.
type Decision struct {
	Approach string
	Asker    int // 0 = the first team's asking node
	RuleRun      // empty unless Approach is protocol
	Decision claim.Decision
	NUsed    int
	Reason   string
	Hours    float64 // decision time: 0 for use or hold; a wait lasts until the owner is back
}

// Outcome is the result of one trial.
type Outcome struct {
	TrueStatus   claim.Status
	OwnerFault   OwnerFault
	OwnerClaims  int     // claims the owner's node made
	ArrivedHours float64 // when the asker first held the owner's newest claim; NaN if never
	// ConvergedHours: hours from the owner's last claim until every node online
	// at that hour held it (convergence time). One gossip round per hour, so it
	// is also a number of rounds. NaN if it never happened before the ask.
	ConvergedHours float64
	Decisions      []Decision
}

// node is a simulated node: the real gossip replica plus when it is online.
type node struct {
	*gossip.Replica
	online func(h float64) bool
}

func newNode(id claim.NodeID, online func(float64) bool) *node {
	return &node{Replica: gossip.NewReplica(id.Name(), claimlog.New()), online: online}
}

// make records a new claim by this node. Simulated claims are always valid and
// the log is in memory, so an error is a bug.
func (n *node) make(c claim.Claim) claim.Claim {
	c, err := n.Make(c)
	if err != nil {
		panic("sim: " + err.Error())
	}
	return c
}

// sync is one full anti-entropy round between a and b, with the real gossip code.
func sync(a, b *node) {
	if _, err := a.Round(context.Background(), gossip.Local{R: b.Replica}); err != nil {
		panic("sim: " + err.Error())
	}
}

// event is a claim a node makes at a given hour.
type event struct {
	hour float64
	by   *node
	c    claim.Claim
}

// Run simulates one trial and records every planned decision at ask time.
func Run(s Setting, plan Plan, r *rand.Rand) Outcome {
	ttl := time.Duration(s.ClaimTTLHours * float64(time.Hour))
	out := Outcome{ArrivedHours: math.NaN(), ConvergedHours: math.NaN()}

	// Truth and versions. A stale owner's claims are about v1; the code moved to v2.
	out.TrueStatus = claim.NotReady
	if r.Float64() < s.PReady {
		out.TrueStatus = claim.Ready
	}
	current := "v1"

	// Nodes.
	always := func(float64) bool { return true }
	ownerNode := newNode(owner, func(h float64) bool { return h < s.OwnerOnlineHours })
	askerNode := newNode(asker, always)
	nodes := []*node{ownerNode, askerNode}
	addNode := func(name string) *node {
		n := newNode(claim.NodeID("node:"+name), always)
		nodes = append(nodes, n)
		return n
	}

	var events []event
	mk := func(h float64, by *node, status claim.Status, based claim.BasedOn, trig claim.Trigger, version string) {
		c := claim.Claim{
			Item: item, AboutVersion: version, Status: status, BasedOn: based, DerivedFrom: []string{},
			Published: claim.Push, Trigger: trig, MadeAt: at(h), ExpiresAt: at(h).Add(ttl),
		}
		if status == claim.NotReady {
			c.ReasonType = claim.InProgress
		}
		events = append(events, event{hour: h, by: by, c: c})
	}

	// Owner's assistant.
	u := r.Float64()
	ownerStatus, ownerVersion := out.TrueStatus, current
	switch {
	case u < s.POwnerSilent:
		out.OwnerFault = FaultSilent
	case u < s.POwnerSilent+s.POwnerUnknown:
		out.OwnerFault, ownerStatus = FaultUnknown, claim.Unknown
	case u < s.POwnerSilent+s.POwnerUnknown+s.POwnerWrong:
		out.OwnerFault, ownerStatus = FaultWrong, opposite(out.TrueStatus)
	case u < s.POwnerSilent+s.POwnerUnknown+s.POwnerWrong+s.POwnerStale:
		// A commit after the owner's last chat: claims stay about v1, the code is v2,
		// and what the owner last said is a coin flip relative to the truth now.
		out.OwnerFault, ownerVersion, current = FaultStale, "v1", "v2"
		ownerStatus = []claim.Status{claim.Ready, claim.NotReady}[r.IntN(2)]
	default:
		out.OwnerFault = FaultCorrect
	}
	if out.OwnerFault != FaultSilent {
		mk(0, ownerNode, ownerStatus, claim.OwnerChat, claim.ItemVisible, ownerVersion)
		// Renew before expiry while online (D10 before_expiry).
		for h := 0.9 * s.ClaimTTLHours; h < s.OwnerOnlineHours; h += 0.9 * s.ClaimTTLHours {
			mk(h, ownerNode, ownerStatus, claim.OwnerChat, claim.BeforeExpiry, ownerVersion)
		}
		// Handoff just before going offline (best effort).
		if s.OwnerOnlineHours > 0 && r.Float64() < s.PHandoff {
			mk(math.Nextafter(s.OwnerOnlineHours, 0), ownerNode, ownerStatus, claim.OwnerChat, claim.GoingOffline, ownerVersion)
		}
	}

	// Colleagues read the visible signals at a random time before the ask.
	visible := claim.Ready
	if out.TrueStatus == claim.NotReady && r.Float64() >= s.PVisibleReady {
		visible = claim.NotReady
	}
	for i := range s.CopyingColleagues {
		mk(r.Float64()*s.AskAtHours, addNode(fmt.Sprintf("colleague%d", i)), visible, claim.Code, "", current)
	}

	// Teammates the owner told directly, while online. They know the truth now.
	for i := range s.ToldTeammates {
		mk(r.Float64()*s.OwnerOnlineHours, addNode(fmt.Sprintf("teammate%d", i)), out.TrueStatus, claim.OwnerSaid, claim.OwnerTold, current)
	}
	for i := range s.ExtraNodes {
		addNode(fmt.Sprintf("extra%d", i))
	}
	// One asking node per team. Extra askers are added last, so a config with
	// one asker gives exactly the same trial as before askers existed.
	askers := []*node{askerNode}
	for i := 2; i <= s.Askers; i++ {
		askers = append(askers, addNode(fmt.Sprintf("asker%d", i)))
	}

	// Hour by hour: make the claims due, then each online node syncs with one
	// random online peer (the whole sync may be dropped).
	var ownerNewest string
	var ownerNewestHour float64
	for h := 0; float64(h) <= s.AskAtHours; h++ {
		hour := float64(h)
		for _, e := range events {
			if e.hour >= hour && e.hour < hour+1 && e.hour <= s.AskAtHours {
				c := e.by.make(e.c)
				if e.by == ownerNode {
					ownerNewest, ownerNewestHour = c.ID, hour
					out.OwnerClaims++
					out.ConvergedHours = math.NaN() // a newer claim: start measuring again
				}
			}
		}
		var online []*node
		for _, n := range nodes {
			if n.online(hour) {
				online = append(online, n)
			}
		}
		r.Shuffle(len(online), func(i, j int) { online[i], online[j] = online[j], online[i] })
		for i, n := range online {
			if len(online) < 2 {
				break
			}
			peer := online[(i+1+r.IntN(len(online)-1))%len(online)] // any other online node
			if r.Float64() < s.PDrop {
				continue
			}
			sync(n, peer)
		}
		if ownerNewest != "" && math.IsNaN(out.ArrivedHours) && askerNode.Log.Has(ownerNewest) {
			out.ArrivedHours = hour
		}
		if ownerNewest != "" && math.IsNaN(out.ConvergedHours) && allHold(online, ownerNewest) {
			out.ConvergedHours = hour - ownerNewestHour
		}
	}

	// Board faults are drawn after the gossip loop, so they never change what
	// the protocol sees (configs without the board give the same results).
	boardForgot := r.Float64() < s.PBoardForget
	boardDown := r.Float64() < s.PBoardDown

	waitHours := s.OwnerBackHours - s.AskAtHours
	decide := func(approach string, asker int, rr RuleRun, d claim.Decision, used int, reason string) {
		hours := 0.0
		if d == claim.Wait {
			hours = waitHours
		}
		out.Decisions = append(out.Decisions, Decision{Approach: approach, Asker: asker, RuleRun: rr,
			Decision: d, NUsed: used, Reason: reason, Hours: hours})
	}
	ask := at(s.AskAtHours)
	for i, a := range askers {
		for _, approach := range plan.Approaches {
			switch approach {
			case VisibleOnly:
				d, reason := claim.Hold, "visible signals say not ready"
				if visible == claim.Ready {
					d, reason = claim.Use, "visible signals say ready"
				}
				decide(approach, i, RuleRun{}, d, 0, reason)
			case Board:
				d, reason := boardDecision(boardForgot, boardDown, ownerVersion, current, out.TrueStatus)
				decide(approach, i, RuleRun{}, d, 0, reason)
			case WaitOwner:
				decide(approach, i, RuleRun{}, claim.Wait, 0, "wait for the owner")
			case OwnerOnly:
				d, reason := claim.Wait, "the owner's node is offline (D9)"
				if ownerNode.online(s.AskAtHours) {
					d, reason = fromStatus(ownerStatus, out.OwnerFault), "the owner's assistant answered"
				}
				decide(approach, i, RuleRun{}, d, 0, reason)
			case Protocol:
				in := rules.Input{Item: item, Version: current, Owner: owner, Now: ask, Claims: a.Log.ForItem(item)}
				for _, rr := range plan.Rules {
					rule, ok := rules.Get(rr.Rule)
					if !ok {
						panic("unknown rule " + rr.Rule) // configs are validated before running
					}
					in.Params = rr.Params
					res := rule(in)
					decide(approach, i, rr, res.Decision, len(res.Used), res.Reason)
				}
			default:
				panic("unknown approach " + approach) // configs are validated before running
			}
		}
	}
	return out
}

// boardDecision: the owner writes the true status by hand when the item is
// merged (or forgets to). Entries don't expire, but can be about an old version.
func boardDecision(forgot, down bool, entryVersion, current string, truth claim.Status) (claim.Decision, string) {
	switch {
	case down:
		return claim.Wait, "the board is down"
	case forgot:
		return claim.Wait, "the owner never wrote the board"
	case entryVersion != current:
		return claim.Wait, "the board entry is about another version"
	case truth == claim.Ready:
		return claim.Use, "the board says ready"
	}
	return claim.Hold, "the board says not ready"
}

// fromStatus maps an owner's-assistant answer to a decision (owner_only).
func fromStatus(st claim.Status, f OwnerFault) claim.Decision {
	switch {
	case f == FaultSilent || st == claim.Unknown:
		return claim.Wait
	case st == claim.Ready:
		return claim.Use
	}
	return claim.Hold
}

// allHold reports whether every node in ns holds the claim. An empty set
// (nobody online) does not count as converged.
func allHold(ns []*node, id string) bool {
	for _, n := range ns {
		if !n.Log.Has(id) {
			return false
		}
	}
	return len(ns) > 0
}

func opposite(s claim.Status) claim.Status {
	if s == claim.Ready {
		return claim.NotReady
	}
	return claim.Ready
}
