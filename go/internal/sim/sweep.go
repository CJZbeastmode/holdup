package sim

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strconv"

	"github.com/CJZbeastmode/holdup/go/internal/rules"
)

// Config is one experiment, read from experiments/<name>.json.
type Config struct {
	Name   string `json:"name"`
	Seed   uint64 `json:"seed"`
	Trials int    `json:"trials"` // per sweep point

	Approaches       []string `json:"approaches"`          // default [protocol]
	Rules            []string `json:"rules"`               // default R1–R5
	K                []int    `json:"k"`                   // default [1]
	OwnerSaidIsOwner []bool   `json:"owner_said_is_owner"` // default [false]

	// Base overrides DefaultSetting; Sweep lists values per setting field.
	// Every combination of swept values is one sweep point.
	Base  map[string]any   `json:"base"`
	Sweep map[string][]any `json:"sweep"`
}

// LoadConfig reads and validates a config file.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if len(c.Rules) == 0 {
		c.Rules = rules.Names
	}
	for _, a := range c.Approaches {
		if !slices.Contains(Approaches, a) {
			return Config{}, fmt.Errorf("%s: unknown approach %q (want one of %v)", path, a, Approaches)
		}
	}
	if len(c.K) == 0 {
		c.K = []int{1}
	}
	if len(c.OwnerSaidIsOwner) == 0 {
		c.OwnerSaidIsOwner = []bool{false}
	}
	if c.Name == "" || c.Trials < 1 {
		return Config{}, fmt.Errorf("%s: name and trials (>= 1) are required", path)
	}
	for _, r := range c.Rules {
		if _, ok := rules.Get(r); !ok {
			return Config{}, fmt.Errorf("%s: unknown rule %q", path, r)
		}
	}
	if _, err := c.Points(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Plan is what every trial decides. Without approaches, only the protocol.
func (c Config) Plan() Plan {
	approaches := c.Approaches
	if len(approaches) == 0 {
		approaches = []string{Protocol}
	}
	return Plan{Approaches: approaches, Rules: c.RuleRuns()}
}

// RuleRuns lists every rule × K × owner's-side combination.
func (c Config) RuleRuns() []RuleRun {
	var out []RuleRun
	for _, r := range c.Rules {
		for _, k := range c.K {
			for _, ownerSaid := range c.OwnerSaidIsOwner {
				out = append(out, RuleRun{Rule: r, Params: rules.Params{K: k, OwnerSaidIsOwner: ownerSaid}})
			}
		}
	}
	return out
}

// Points expands Base and Sweep into validated settings, in a fixed order.
func (c Config) Points() ([]Setting, error) {
	keys := make([]string, 0, len(c.Sweep))
	for k := range c.Sweep {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	combos := []map[string]any{{}}
	for _, k := range keys {
		if len(c.Sweep[k]) == 0 {
			return nil, fmt.Errorf("sweep %q has no values", k)
		}
		var next []map[string]any
		for _, combo := range combos {
			for _, v := range c.Sweep[k] {
				m := map[string]any{k: v}
				for ck, cv := range combo {
					m[ck] = cv
				}
				next = append(next, m)
			}
		}
		combos = next
	}

	var out []Setting
	for _, combo := range combos {
		s := DefaultSetting()
		for _, layer := range []map[string]any{c.Base, combo} {
			raw, _ := json.Marshal(layer)
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&s); err != nil {
				return nil, fmt.Errorf("setting %v: %w", layer, err)
			}
		}
		if err := s.Validate(); err != nil {
			return nil, fmt.Errorf("setting %v: %w", combo, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// fixedColumns come first in the CSV; setting fields follow, sorted.
var fixedColumns = []string{
	"experiment", "point", "trial", "seed", "approach", "asker", "rule", "k", "owner_said_is_owner",
	"true_status", "decision", "decision_time_h", "n_used", "owner_fault", "owner_claims",
	"owner_claim_arrived_h", "owner_claim_converged_h",
}

// RunConfig runs every trial of every point and writes one CSV row per
// (trial, asker, approach, and for the protocol rule run). Rows are raw
// records; all metrics are computed later (D6).
func RunConfig(c Config, w io.Writer) (rows int, err error) {
	points, err := c.Points()
	if err != nil {
		return 0, err
	}
	plan := c.Plan()
	cw := csv.NewWriter(w)

	var settingCols []string
	for k := range DefaultSetting().Fields() {
		settingCols = append(settingCols, k)
	}
	sort.Strings(settingCols)
	if err := cw.Write(append(append([]string{}, fixedColumns...), settingCols...)); err != nil {
		return 0, err
	}

	for p, s := range points {
		fields := s.Fields()
		settingVals := make([]string, len(settingCols))
		for i, k := range settingCols {
			settingVals[i] = fmt.Sprint(fields[k])
		}
		for t := range c.Trials {
			// Each trial has its own stream: reproducible and independent of
			// how many points or trials come before it.
			r := rand.New(rand.NewPCG(c.Seed, uint64(p)<<32|uint64(t)))
			o := Run(s, plan, r)
			arrived, converged := hours(o.ArrivedHours), hours(o.ConvergedHours)
			for _, d := range o.Decisions {
				k, ownerSaid := "", "" // only the protocol has rule parameters
				if d.Approach == Protocol {
					k, ownerSaid = strconv.Itoa(max(d.Params.K, 1)), strconv.FormatBool(d.Params.OwnerSaidIsOwner)
				}
				row := []string{
					c.Name, strconv.Itoa(p), strconv.Itoa(t), strconv.FormatUint(c.Seed, 10),
					d.Approach, strconv.Itoa(d.Asker), d.Rule, k, ownerSaid,
					string(o.TrueStatus), string(d.Decision), hours(d.Hours), strconv.Itoa(d.NUsed),
					string(o.OwnerFault), strconv.Itoa(o.OwnerClaims), arrived, converged,
				}
				if err := cw.Write(append(row, settingVals...)); err != nil {
					return rows, err
				}
				rows++
			}
		}
	}
	cw.Flush()
	return rows, errors.Join(cw.Error())
}

// hours formats a time in hours for the CSV; NaN (never) is an empty cell.
func hours(h float64) string {
	if math.IsNaN(h) {
		return ""
	}
	return strconv.FormatFloat(h, 'f', -1, 64)
}
