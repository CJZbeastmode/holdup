package sim

import (
	"bytes"
	"encoding/csv"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/rules"
)

func allRules() Plan {
	var runs []RuleRun
	for _, n := range rules.Names {
		runs = append(runs, RuleRun{Rule: n})
	}
	return Plan{Approaches: []string{Protocol}, Rules: runs}
}

// perfect: no owner faults, always a handoff, no drops.
func perfect() Setting {
	s := DefaultSetting()
	s.POwnerSilent, s.POwnerUnknown, s.POwnerWrong, s.POwnerStale = 0, 0, 0, 0
	s.PHandoff = 1
	return s
}

func decisionOf(o Outcome, rule string) claim.Decision {
	for _, d := range o.Decisions {
		if d.Rule == rule {
			return d.Decision
		}
	}
	return ""
}

// With a correct owner and a reliable network, the owner's claim always
// reaches the asker before the ask, and R2–R5 are always right.
func TestPerfectOwnerConverges(t *testing.T) {
	for seed := range uint64(300) {
		o := Run(perfect(), allRules(), rand.New(rand.NewPCG(seed, 0)))
		if math.IsNaN(o.ArrivedHours) {
			t.Fatalf("seed %d: owner's claim never reached the asker", seed)
		}
		want := claim.Use
		if o.TrueStatus == claim.NotReady {
			want = claim.Hold
		}
		for _, r := range []string{"R2", "R3", "R4", "R5"} {
			if got := decisionOf(o, r); got != want {
				t.Fatalf("seed %d: %s = %s, want %s (truth %s)", seed, r, got, want, o.TrueStatus)
			}
		}
	}
}

// R1 is outvoted by copies of the code: 3 colleagues say ready, the owner says
// not ready.
func TestCopiesOutvoteOwnerUnderR1(t *testing.T) {
	s := perfect()
	s.PReady = 0
	s.CopyingColleagues = 3
	o := Run(s, allRules(), rand.New(rand.NewPCG(1, 1)))
	if got := decisionOf(o, "R1"); got != claim.Use {
		t.Errorf("R1 = %s, want use (wrong go-ahead)", got)
	}
	for _, r := range []string{"R2", "R3", "R4", "R5"} {
		if got := decisionOf(o, r); got != claim.Hold {
			t.Errorf("%s = %s, want hold", r, got)
		}
	}
}

// The owner's node is offline from owner_online_hours (D9): with no handoff
// and a claim lifetime shorter than the absence, the owner's claim lapses.
func TestClaimLapsesWhileOwnerOffline(t *testing.T) {
	s := perfect()
	s.PReady = 0
	s.PHandoff = 0
	s.ClaimTTLHours = 10 // made at 0, renewed at 9 and 18 while online, last expires at 28 < ask at 72
	s.CopyingColleagues = 1
	o := Run(s, allRules(), rand.New(rand.NewPCG(2, 2)))
	if o.OwnerClaims != 3 {
		t.Fatalf("owner claims = %d, want 3 (initial + renewals at 9 and 18)", o.OwnerClaims)
	}
	for _, d := range o.Decisions {
		if d.Decision == claim.Hold {
			t.Errorf("%s = hold (%s): the lapsed not_ready should no longer block", d.Rule, d.Reason)
		}
	}
	if got := decisionOf(o, "R5"); got != claim.Wait {
		t.Errorf("R5 = %s, want wait", got)
	}
}

func TestSilentOwnerMakesNoClaims(t *testing.T) {
	s := perfect()
	s.POwnerSilent = 1
	o := Run(s, allRules(), rand.New(rand.NewPCG(3, 3)))
	if o.OwnerFault != FaultSilent || o.OwnerClaims != 0 || !math.IsNaN(o.ArrivedHours) {
		t.Errorf("silent owner: fault=%s claims=%d arrived=%v", o.OwnerFault, o.OwnerClaims, o.ArrivedHours)
	}
	if got := decisionOf(o, "R5"); got != claim.Wait {
		t.Errorf("R5 = %s, want wait with no owner's side", got)
	}
}

// Dropping every sync: nothing spreads, so the asker holds no claims.
func TestAllDropped(t *testing.T) {
	s := perfect()
	s.PDrop = 1
	o := Run(s, allRules(), rand.New(rand.NewPCG(4, 4)))
	for _, d := range o.Decisions {
		if d.NUsed != 0 || d.Decision != claim.Wait {
			t.Errorf("%s: used %d claims, decided %s; want 0 and wait", d.Rule, d.NUsed, d.Decision)
		}
	}
}

func TestRunIsReproducible(t *testing.T) {
	s := DefaultSetting()
	a := Run(s, allRules(), rand.New(rand.NewPCG(9, 9)))
	b := Run(s, allRules(), rand.New(rand.NewPCG(9, 9)))
	if a.TrueStatus != b.TrueStatus || a.OwnerFault != b.OwnerFault || len(a.Decisions) != len(b.Decisions) {
		t.Fatal("same seed, different outcome")
	}
	for i := range a.Decisions {
		if a.Decisions[i] != b.Decisions[i] {
			t.Fatalf("same seed, different decision: %+v vs %+v", a.Decisions[i], b.Decisions[i])
		}
	}
}

func TestPointsExpandSweep(t *testing.T) {
	c := Config{
		Name: "t", Trials: 1,
		Base:  map[string]any{"p_ready": 0.3},
		Sweep: map[string][]any{"copying_colleagues": {0, 2}, "claim_ttl_hours": {24, 168}},
	}
	pts, err := c.Points()
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 4 {
		t.Fatalf("got %d points, want 4", len(pts))
	}
	for _, p := range pts {
		if p.PReady != 0.3 {
			t.Errorf("base not applied: %+v", p)
		}
	}
	if pts[0].ClaimTTLHours != 24 || pts[0].CopyingColleagues != 0 || pts[3].ClaimTTLHours != 168 || pts[3].CopyingColleagues != 2 {
		t.Errorf("unexpected order: %+v ... %+v", pts[0], pts[3])
	}

	bad := c
	bad.Sweep = map[string][]any{"no_such_field": {1}}
	if _, err := bad.Points(); err == nil {
		t.Error("unknown sweep field should fail")
	}
	bad.Sweep = map[string][]any{"p_drop": {1.5}}
	if _, err := bad.Points(); err == nil {
		t.Error("invalid probability should fail")
	}
}

func TestRunConfigCSV(t *testing.T) {
	c := Config{Name: "t", Seed: 1, Trials: 3, Rules: []string{"R1", "R5"}, K: []int{1, 2}, OwnerSaidIsOwner: []bool{false},
		Sweep: map[string][]any{"copying_colleagues": {0, 1}}}
	var buf bytes.Buffer
	rows, err := RunConfig(c, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * 3 * 2 * 2; rows != want { // points × trials × rules × k
		t.Fatalf("rows = %d, want %d", rows, want)
	}
	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := strings.Join(records[0], ",")
	for _, col := range []string{"rule", "decision", "true_status", "copying_colleagues", "claim_ttl_hours"} {
		if !strings.Contains(header, col) {
			t.Errorf("header missing %q: %s", col, header)
		}
	}
	if len(records) != rows+1 {
		t.Errorf("%d records, want %d", len(records), rows+1)
	}
}

// Every simulator config (experiments/sq2-*.json, sq3-*.json) must load. Other
// configs (sq1-*, live-*) are for the Python runners.
func TestExperimentConfigsLoad(t *testing.T) {
	sq2, _ := filepath.Glob("../../../experiments/sq2-*.json")
	sq3, _ := filepath.Glob("../../../experiments/sq3-*.json")
	paths := append(sq2, sq3...)
	if len(paths) == 0 {
		t.Skip("no simulator configs")
	}
	for _, p := range paths {
		if _, err := LoadConfig(p); err != nil {
			t.Errorf("%v", err)
		}
	}
}

// Convergence time: with no message loss the owner's last claim reaches every
// online node; when every sync is dropped it never does.
func TestConvergenceTime(t *testing.T) {
	s := DefaultSetting()
	s.POwnerSilent, s.POwnerUnknown, s.POwnerWrong, s.POwnerStale = 0, 0, 0, 0
	s.CopyingColleagues, s.ExtraNodes = 0, 6
	for trial := range 50 {
		o := Run(s, Plan{}, rand.New(rand.NewPCG(9, uint64(trial))))
		if math.IsNaN(o.ConvergedHours) || o.ConvergedHours < 0 || o.ConvergedHours > 10 {
			t.Fatalf("trial %d: converged after %v rounds, want a small number", trial, o.ConvergedHours)
		}
	}
	s.PDrop = 1
	if o := Run(s, Plan{}, rand.New(rand.NewPCG(9, 0))); !math.IsNaN(o.ConvergedHours) {
		t.Errorf("with every sync dropped: converged after %v, want never", o.ConvergedHours)
	}
}

func all() Plan {
	p := allRules()
	p.Approaches = Approaches
	return p
}

func decisionsOf(o Outcome, approach string, asker int) []Decision {
	var out []Decision
	for _, d := range o.Decisions {
		if d.Approach == approach && d.Asker == asker {
			out = append(out, d)
		}
	}
	return out
}

func TestEveryApproachDecides(t *testing.T) {
	s := perfect()
	s.Askers, s.PBoardForget, s.PBoardDown = 2, 0, 0
	for trial := range 30 {
		o := Run(s, all(), rand.New(rand.NewPCG(5, uint64(trial))))
		if want := 2 * (4 + len(rules.Names)); len(o.Decisions) != want {
			t.Fatalf("%d decisions, want %d", len(o.Decisions), want)
		}
		for asker := range 2 {
			w := decisionsOf(o, WaitOwner, asker)[0]
			if w.Decision != claim.Wait || w.Hours != s.OwnerBackHours-s.AskAtHours {
				t.Errorf("wait_owner: %+v", w)
			}
			if d := decisionsOf(o, OwnerOnly, asker)[0]; d.Decision != claim.Wait {
				t.Errorf("owner_only while the owner is offline: %+v (D9)", d)
			}
			// A correct owner who doesn't forget: the board is right.
			want := claim.Hold
			if o.TrueStatus == claim.Ready {
				want = claim.Use
			}
			if d := decisionsOf(o, Board, asker)[0]; d.Decision != want || d.Hours != 0 {
				t.Errorf("board: %+v, want %s", d, want)
			}
			// Visible signals always say ready by default (p_visible_ready = 1).
			if d := decisionsOf(o, VisibleOnly, asker)[0]; d.Decision != claim.Use {
				t.Errorf("visible_only: %+v", d)
			}
		}
	}
}

func TestBoardFaults(t *testing.T) {
	s := perfect()
	for name, change := range map[string]func(*Setting){
		"forgot":      func(s *Setting) { s.PBoardForget = 1 },
		"down":        func(s *Setting) { s.PBoardDown = 1 },
		"old version": func(s *Setting) { s.POwnerStale = 1 }, // a commit after the owner's entry
	} {
		c := s
		change(&c)
		o := Run(c, Plan{Approaches: []string{Board}}, rand.New(rand.NewPCG(6, 6)))
		if d := o.Decisions[0]; d.Decision != claim.Wait {
			t.Errorf("%s: board decided %s (%s), want wait", name, d.Decision, d.Reason)
		}
	}
}

// The board is one place, so teams always agree on it; protocol nodes decide
// on their own logs, so with lost messages they sometimes don't.
func TestAgreement(t *testing.T) {
	s := DefaultSetting()
	s.Askers, s.PDrop, s.ClaimTTLHours = 2, 0.6, 30
	disagreements := 0
	for trial := range 300 {
		o := Run(s, all(), rand.New(rand.NewPCG(7, uint64(trial))))
		if a, b := decisionsOf(o, Board, 0)[0], decisionsOf(o, Board, 1)[0]; a.Decision != b.Decision {
			t.Fatalf("teams disagree on the board: %s vs %s", a.Decision, b.Decision)
		}
		a, b := decisionsOf(o, Protocol, 0), decisionsOf(o, Protocol, 1)
		for i := range a {
			if a[i].Decision != b[i].Decision {
				disagreements++
			}
		}
	}
	if disagreements == 0 {
		t.Error("protocol teams never disagreed, even with 60% of syncs lost")
	}
}

func TestConfigApproaches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"name": "c", "trials": 1, "approaches": ["board", "magic"]}`)
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "magic") {
		t.Errorf("unknown approach: %v", err)
	}
	write(`{"name": "c", "trials": 1}`)
	c, err := LoadConfig(path)
	if err != nil || len(c.Plan().Approaches) != 1 || c.Plan().Approaches[0] != Protocol {
		t.Errorf("default plan: %+v, %v", c.Plan(), err)
	}
}
