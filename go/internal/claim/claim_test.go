package claim

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestStatusValid(t *testing.T) {
	for _, s := range []Status{Ready, NotReady, Unknown} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []Status{"", "done", "READY"} {
		if s.Valid() {
			t.Errorf("%q should be invalid", s)
		}
	}
}

// The Go type must read the schema example without unknown or missing fields,
// so the two can't drift apart silently.
func TestSchemaExampleRoundTrip(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/schemas/examples/claim.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Claim
	if err := dec.Decode(&c); err != nil {
		t.Fatalf("decode schema example: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("schema example should be valid: %v", err)
	}
	if c.MadeBy.Name() != "alice" || c.Seq() != 7 {
		t.Errorf("made_by/clock not read correctly: %q seq %d", c.MadeBy, c.Seq())
	}

	out, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var want, got map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if !bytes.Equal(wantJSON, gotJSON) {
		t.Errorf("round trip changed the claim:\nwant %s\ngot  %s", wantJSON, gotJSON)
	}
}

func TestMarshalEmptyDerivedFrom(t *testing.T) {
	out, err := json.Marshal(Claim{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte(`"derived_from":[]`)) {
		t.Errorf("derived_from should be [], got %s", out)
	}
}

func TestValidate(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	good := Claim{
		ID: "cl-1", Item: "flag:x", AboutVersion: "v1", Status: NotReady, ReasonType: InProgress,
		BasedOn: OwnerChat, MadeBy: "node:alice", Clock: map[string]uint64{"alice": 1},
		Published: Push, MadeAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("good claim: %v", err)
	}
	bad := map[string]func(*Claim){
		"ready with reason_type":    func(c *Claim) { c.Status = Ready },
		"not_ready without reason":  func(c *Claim) { c.ReasonType = "" },
		"claim without derived":     func(c *Claim) { c.BasedOn = FromClaim },
		"maker missing from clock":  func(c *Claim) { c.Clock = map[string]uint64{"bob": 1} },
		"expires before made":       func(c *Claim) { c.ExpiresAt = now },
		"item without kind":         func(c *Claim) { c.Item = "x" },
		"made_by without node: tag": func(c *Claim) { c.MadeBy = "alice" },
	}
	for name, mutate := range bad {
		c := good
		mutate(&c)
		if c.Validate() == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	c := Claim{ExpiresAt: now}
	if !c.Expired(now) {
		t.Error("a claim is expired at its expiry time")
	}
	if c.Expired(now.Add(-time.Second)) {
		t.Error("a claim is not expired before its expiry time")
	}
}
