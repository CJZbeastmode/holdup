// Package claim holds the record types shared by the node, the rules and the
// simulator. They mirror docs/schemas/claim.schema.json; change both together.
package claim

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/clock"
)

// Status is what a claim says about a work item.
type Status string

const (
	Ready    Status = "ready"
	NotReady Status = "not_ready"
	Unknown  Status = "unknown"
)

// Valid reports whether s is one of the statuses allowed by the claim schema.
func (s Status) Valid() bool {
	switch s {
	case Ready, NotReady, Unknown:
		return true
	}
	return false
}

// Decision is the output of a decision rule.
type Decision string

const (
	Use  Decision = "use"
	Hold Decision = "hold"
	Wait Decision = "wait"
)

// ReasonType says why an item is not ready (D4). Decision rules never read it.
type ReasonType string

const (
	InProgress    ReasonType = "in_progress"
	PlannedChange ReasonType = "planned_change"
	BeingRemoved  ReasonType = "being_removed"
	Blocked       ReasonType = "blocked"
	OtherReason   ReasonType = "other"
)

// BasedOn is the evidence behind a claim (D10).
type BasedOn string

const (
	OwnerChat BasedOn = "owner_chat" // the owner's own chat; owner's node only
	OwnerSaid BasedOn = "owner_said" // the owner told this person directly
	Code      BasedOn = "code"
	Tests     BasedOn = "tests"
	Ticket    BasedOn = "ticket"
	FromClaim BasedOn = "claim" // repeats the claims in DerivedFrom
)

// Visible reports whether b is a visible signal (code, tests or ticket).
func (b BasedOn) Visible() bool { return b == Code || b == Tests || b == Ticket }

// Published says how a claim was written.
type Published string

const (
	Push Published = "push"
	Pull Published = "pull"
)

// Trigger is what made an assistant write a claim (D10).
type Trigger string

const (
	StatusChange Trigger = "status_change"
	ItemVisible  Trigger = "item_visible"
	NewCommit    Trigger = "new_commit"
	GoingOffline Trigger = "going_offline"
	BeforeExpiry Trigger = "before_expiry"
	OwnerTold    Trigger = "owner_told"
	Asked        Trigger = "asked"
)

// NodeID identifies a node, written "node:<name>".
type NodeID string

// Name returns the node name without the "node:" prefix. Vector clocks use it.
func (n NodeID) Name() string { return strings.TrimPrefix(string(n), "node:") }

// Item is a work item, written "kind:name", e.g. "flag:new_refund_flow".
type Item string

// Claim is one node's statement about a work item.
type Claim struct {
	ID           string     `json:"id"`
	Item         Item       `json:"item"`
	AboutVersion string     `json:"about_version"`
	Status       Status     `json:"status"`
	ReasonType   ReasonType `json:"reason_type,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	BasedOn      BasedOn    `json:"based_on"`
	DerivedFrom  []string   `json:"derived_from"`
	MadeBy       NodeID     `json:"made_by"`
	Clock        clock.VC   `json:"clock"`
	Published    Published  `json:"published"`
	Trigger      Trigger    `json:"trigger,omitempty"`
	MadeAt       time.Time  `json:"made_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
}

// MarshalJSON writes derived_from as [] instead of null, as the schema requires.
func (c Claim) MarshalJSON() ([]byte, error) {
	type plain Claim
	if c.DerivedFrom == nil {
		c.DerivedFrom = []string{}
	}
	return json.Marshal(plain(c))
}

// Seq is the claim's position in its maker's own sequence: the maker's entry in
// the vector clock. A node ticks its own entry for every claim it makes, so a
// higher Seq from the same maker is always the newer claim.
func (c Claim) Seq() uint64 { return c.Clock[c.MadeBy.Name()] }

// Expired reports whether the claim no longer counts at time now.
func (c Claim) Expired(now time.Time) bool { return !now.Before(c.ExpiresAt) }

// Validate checks the rules of the claim schema that the Go type can't express.
// It does not replace schema validation of incoming JSON.
func (c Claim) Validate() error {
	var errs []error
	if !strings.HasPrefix(c.ID, "cl-") {
		errs = append(errs, fmt.Errorf("id %q must start with cl-", c.ID))
	}
	if kind, name, ok := strings.Cut(string(c.Item), ":"); !ok || kind == "" || name == "" {
		errs = append(errs, fmt.Errorf("item %q must be kind:name", c.Item))
	}
	if c.AboutVersion == "" {
		errs = append(errs, errors.New("about_version is empty"))
	}
	if !c.Status.Valid() {
		errs = append(errs, fmt.Errorf("invalid status %q", c.Status))
	}
	if (c.Status == NotReady) != (c.ReasonType != "") {
		errs = append(errs, errors.New("reason_type is required for not_ready and forbidden otherwise"))
	}
	if c.BasedOn == FromClaim && len(c.DerivedFrom) == 0 {
		errs = append(errs, errors.New("based_on claim needs derived_from"))
	}
	if !strings.HasPrefix(string(c.MadeBy), "node:") || c.MadeBy.Name() == "" {
		errs = append(errs, fmt.Errorf("made_by %q must be node:<name>", c.MadeBy))
	}
	if c.Seq() == 0 {
		errs = append(errs, errors.New("clock must include the maker's own entry (> 0)"))
	}
	if !c.ExpiresAt.After(c.MadeAt) {
		errs = append(errs, errors.New("expires_at must be after made_at"))
	}
	return errors.Join(errs...)
}
