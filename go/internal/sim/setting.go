// Package sim simulates one work item, its owner, colleagues and an asking
// node, gossiping claims on a fake clock, and records what each decision rule
// decides. See README.md for the model.
package sim

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Setting is one point in a sweep: every knob of the model. Times are in
// simulated hours from the moment the item is merged (t = 0).
type Setting struct {
	// Truth
	PReady float64 `json:"p_ready"` // chance the item is truly ready

	// Owner's assistant: possibility of it misreads the owner's chat (one draw per trial).
	// The rest of the probability mass is "correct".
	POwnerSilent  float64 `json:"p_owner_silent"`  // misses every trigger: no claim at all
	POwnerUnknown float64 `json:"p_owner_unknown"` // chat unclear: writes unknown
	POwnerWrong   float64 `json:"p_owner_wrong"`   // writes the opposite of the truth
	POwnerStale   float64 `json:"p_owner_stale"`   // a later commit changed things; claims stay about the old version

	// Owner's timeline
	OwnerOnlineHours float64 `json:"owner_online_hours"` // owner (and node) offline after this (D9)
	PHandoff         float64 `json:"p_handoff"`          // chance of a going_offline claim
	ClaimTTLHours    float64 `json:"claim_ttl_hours"`    // claim lifetime; renewed only while online

	// Others
	CopyingColleagues int     `json:"copying_colleagues"` // publish claims from visible signals
	PVisibleReady     float64 `json:"p_visible_ready"`    // chance visible signals say ready when the item is NOT ready
	ToldTeammates     int     `json:"told_teammates"`     // owner told them directly; they publish owner_said
	ExtraNodes        int     `json:"extra_nodes"`        // bystanders that only relay

	// Network and asking
	AskAtHours float64 `json:"ask_at_hours"` // when the asking nodes decide
	PDrop      float64 `json:"p_drop"`       // chance a whole gossip sync is dropped
	Askers     int     `json:"askers"`       // asking nodes, one per team (agreement needs >= 2)

	// Other approaches (SQ3)
	PBoardForget   float64 `json:"p_board_forget"`   // the owner never writes the board
	PBoardDown     float64 `json:"p_board_down"`     // the board is down when asked
	OwnerBackHours float64 `json:"owner_back_hours"` // when the owner is back (ends every wait)
}

// DefaultSetting is the base every experiment config starts from.
func DefaultSetting() Setting {
	return Setting{
		PReady:            0.5,
		POwnerSilent:      0.1,
		POwnerUnknown:     0.1,
		POwnerWrong:       0.05,
		POwnerStale:       0.1,
		OwnerOnlineHours:  24,
		PHandoff:          0.7,
		ClaimTTLHours:     168,
		CopyingColleagues: 2,
		PVisibleReady:     1.0,
		ToldTeammates:     0,
		ExtraNodes:        2,
		AskAtHours:        72,
		PDrop:             0,
		Askers:            1,
		PBoardForget:      0.2,
		PBoardDown:        0.02,
		OwnerBackHours:    264,
	}
}

// Validate checks that probabilities and counts make sense.
func (s Setting) Validate() error {
	var errs []error
	probs := map[string]float64{
		"p_ready": s.PReady, "p_owner_silent": s.POwnerSilent, "p_owner_unknown": s.POwnerUnknown,
		"p_owner_wrong": s.POwnerWrong, "p_owner_stale": s.POwnerStale, "p_handoff": s.PHandoff,
		"p_visible_ready": s.PVisibleReady, "p_drop": s.PDrop,
		"p_board_forget": s.PBoardForget, "p_board_down": s.PBoardDown,
	}
	for name, p := range probs {
		if p < 0 || p > 1 {
			errs = append(errs, fmt.Errorf("%s = %v, must be in [0, 1]", name, p))
		}
	}
	if sum := s.POwnerSilent + s.POwnerUnknown + s.POwnerWrong + s.POwnerStale; sum > 1 {
		errs = append(errs, fmt.Errorf("owner fault probabilities sum to %v > 1", sum))
	}
	if s.CopyingColleagues < 0 || s.ToldTeammates < 0 || s.ExtraNodes < 0 {
		errs = append(errs, errors.New("node counts must be >= 0"))
	}
	if s.Askers < 1 {
		errs = append(errs, errors.New("askers must be >= 1"))
	}
	if s.OwnerBackHours <= s.AskAtHours {
		errs = append(errs, errors.New("owner_back_hours must be after ask_at_hours"))
	}
	if s.ClaimTTLHours <= 0 {
		errs = append(errs, errors.New("claim_ttl_hours must be > 0"))
	}
	if s.OwnerOnlineHours < 0 || s.AskAtHours <= s.OwnerOnlineHours {
		errs = append(errs, errors.New("need 0 <= owner_online_hours < ask_at_hours (the owner is offline when asked)"))
	}
	return errors.Join(errs...)
}

// Fields returns the setting as name → value, for CSV columns.
func (s Setting) Fields() map[string]any {
	raw, _ := json.Marshal(s)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}
