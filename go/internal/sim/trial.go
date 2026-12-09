package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/clock"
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

// RuleRun selects one rule with one set of parameters to evaluate.
type RuleRun struct {
	Rule   string
	Params rules.Params
}

// Decision is what one RuleRun decided in one trial.
type Decision struct {
	RuleRun
	Decision claim.Decision
	NUsed    int
	Reason   string
}

// Outcome is the result of one trial.
type Outcome struct {
	TrueStatus   claim.Status
	OwnerFault   OwnerFault
	OwnerClaims  int     // claims the owner's node made
	ArrivedHours float64 // when the asker first held the owner's newest claim; NaN if never
	Decisions    []Decision
}

type node struct {
	id     claim.NodeID
	log    *claimlog.Log
	clock  clock.VC
	online func(h float64) bool
}

// make records a new claim by this node: tick its clock, append to its log.
func (n *node) make(c claim.Claim) claim.Claim {
	n.clock = n.clock.Tick(n.id.Name())
	c.Clock = n.clock
	c.MadeBy = n.id
	c.ID = fmt.Sprintf("cl-%s-%d", n.id.Name(), c.Seq())
	n.log.Append(c)
	return c
}

func (n *node) receive(c claim.Claim) {
	if n.log.Append(c) {
		n.clock = n.clock.Merge(c.Clock)
	}
}

// sync is one full anti-entropy round between a and b (claimlog README).
func sync(a, b *node) {
	toA := b.log.Missing(a.log.Seen())
	toB := a.log.Missing(b.log.Seen())
	for _, c := range toA {
		a.receive(c)
	}
	for _, c := range toB {
		b.receive(c)
	}
}

// event is a claim a node makes at a given hour.
type event struct {
	hour float64
	by   *node
	c    claim.Claim
}

// Run simulates one trial and evaluates every RuleRun at ask time.
func Run(s Setting, runs []RuleRun, r *rand.Rand) Outcome {
	ttl := time.Duration(s.ClaimTTLHours * float64(time.Hour))
	out := Outcome{ArrivedHours: math.NaN()}

	// Truth and versions. A stale owner's claims are about v1; the code moved to v2.
	out.TrueStatus = claim.NotReady
	if r.Float64() < s.PReady {
		out.TrueStatus = claim.Ready
	}
	current := "v1"

	// Nodes.
	always := func(float64) bool { return true }
	ownerNode := &node{id: owner, log: claimlog.New(), online: func(h float64) bool { return h < s.OwnerOnlineHours }}
	askerNode := &node{id: asker, log: claimlog.New(), online: always}
	nodes := []*node{ownerNode, askerNode}
	newNode := func(name string) *node {
		n := &node{id: claim.NodeID("node:" + name), log: claimlog.New(), online: always}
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
		mk(r.Float64()*s.AskAtHours, newNode(fmt.Sprintf("colleague%d", i)), visible, claim.Code, "", current)
	}

	// Teammates the owner told directly, while online. They know the truth now.
	for i := range s.ToldTeammates {
		mk(r.Float64()*s.OwnerOnlineHours, newNode(fmt.Sprintf("teammate%d", i)), out.TrueStatus, claim.OwnerSaid, claim.OwnerTold, current)
	}
	for i := range s.ExtraNodes {
		newNode(fmt.Sprintf("extra%d", i))
	}

	// Hour by hour: make the claims due, then each online node syncs with one
	// random online peer (the whole sync may be dropped).
	var ownerNewest string
	for h := 0; float64(h) <= s.AskAtHours; h++ {
		hour := float64(h)
		for _, e := range events {
			if e.hour >= hour && e.hour < hour+1 && e.hour <= s.AskAtHours {
				c := e.by.make(e.c)
				if e.by == ownerNode {
					ownerNewest = c.ID
					out.OwnerClaims++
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
		if ownerNewest != "" && math.IsNaN(out.ArrivedHours) && askerNode.log.Has(ownerNewest) {
			out.ArrivedHours = hour
		}
	}

	// The asker decides with what its log holds at ask time.
	in := rules.Input{Item: item, Version: current, Owner: owner, Now: at(s.AskAtHours), Claims: askerNode.log.ForItem(item)}
	for _, rr := range runs {
		rule, ok := rules.Get(rr.Rule)
		if !ok {
			panic("unknown rule " + rr.Rule) // configs are validated before running
		}
		in.Params = rr.Params
		res := rule(in)
		out.Decisions = append(out.Decisions, Decision{RuleRun: rr, Decision: res.Decision, NUsed: len(res.Used), Reason: res.Reason})
	}
	return out
}

func opposite(s claim.Status) claim.Status {
	if s == claim.Ready {
		return claim.NotReady
	}
	return claim.Ready
}
