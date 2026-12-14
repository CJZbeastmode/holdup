package node

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/gossip"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// fakeClock is shared by all nodes in a test.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testNode struct {
	*Server
	http *httptest.Server
}

func start(t *testing.T, clk *fakeClock, cfg Config) *testNode {
	t.Helper()
	cfg.Now = clk.Now
	if cfg.ClaimTTL == 0 {
		cfg.ClaimTTL = 24 * time.Hour
	}
	s := New(cfg, claimlog.New())
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testNode{Server: s, http: ts}
}

// call sends a JSON request and decodes the JSON reply into out (if not nil).
func call(t *testing.T, n *testNode, method, path string, body, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, n.http.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func notReady(version string) ClaimRequest {
	return ClaimRequest{Item: "flag:new_refund_flow", Version: version, Status: claim.NotReady,
		ReasonType: claim.InProgress, Reason: "refund path not finished", BasedOn: claim.OwnerChat,
		Trigger: claim.StatusChange}
}

func ready(basedOn claim.BasedOn) ClaimRequest {
	return ClaimRequest{Item: "flag:new_refund_flow", Version: "c77e01d", Status: claim.Ready, BasedOn: basedOn}
}

func post(t *testing.T, n *testNode, req ClaimRequest) ClaimResponse {
	t.Helper()
	var resp ClaimResponse
	if code := call(t, n, "POST", "/claims", req, &resp); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("POST /claims: %d", code)
	}
	return resp
}

func gossipOnce(t *testing.T, n *testNode) {
	t.Helper()
	if err := n.GossipOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------- claims

func TestPostClaimFillsFields(t *testing.T) {
	alice := start(t, &fakeClock{now: t0}, Config{Name: "alice"})
	var resp ClaimResponse
	if code := call(t, alice, "POST", "/claims", notReady("c77e01d"), &resp); code != http.StatusCreated {
		t.Fatalf("status %d", code)
	}
	c := resp.Claim
	if !resp.Written || c.ID != "cl-alice-1" || c.MadeBy != "node:alice" || c.Published != claim.Push {
		t.Fatalf("got %+v", resp)
	}
	if !c.MadeAt.Equal(t0) || !c.ExpiresAt.Equal(t0.Add(24*time.Hour)) {
		t.Errorf("times %v → %v", c.MadeAt, c.ExpiresAt)
	}
}

func TestWriteOnlyOnChange(t *testing.T) {
	alice := start(t, &fakeClock{now: t0}, Config{Name: "alice"})
	first := post(t, alice, notReady("c77e01d"))
	same := post(t, alice, notReady("c77e01d"))
	if same.Written || same.Claim.ID != first.Claim.ID {
		t.Fatalf("an unchanged status must not write a new claim: %+v", same)
	}
	renew := notReady("c77e01d")
	renew.Trigger = claim.BeforeExpiry
	if !post(t, alice, renew).Written {
		t.Error("a renewal must write")
	}
	if !post(t, alice, notReady("9d02f7c")).Written {
		t.Error("a new version must write")
	}
}

func TestPostClaimRejectsBadRequests(t *testing.T) {
	alice := start(t, &fakeClock{now: t0}, Config{Name: "alice"})
	noReason := notReady("v1")
	noReason.ReasonType = ""
	other := notReady("v1")
	other.By = "bob"
	long := notReady("v1")
	long.Reason = strings.Repeat("x", 201)
	for name, body := range map[string]any{
		"not_ready without reason_type": noReason,
		"writing as another node":       other,
		"reason too long":               long,
		"unknown field (chat text)":     map[string]any{"item": "flag:x", "chat": "..."},
	} {
		var e map[string]string
		if code := call(t, alice, "POST", "/claims", body, &e); code != http.StatusBadRequest || e["error"] == "" {
			t.Errorf("%s: status %d, %v", name, code, e)
		}
	}
	if alice.log.Len() != 0 {
		t.Error("nothing should have been written")
	}
}

func TestGetClaimsHidesExpired(t *testing.T) {
	clk := &fakeClock{now: t0}
	alice := start(t, clk, Config{Name: "alice"})
	post(t, alice, notReady("v1"))
	clk.Add(25 * time.Hour)
	var got struct{ Claims []claim.Claim }
	call(t, alice, "GET", "/claims?item=flag:new_refund_flow", nil, &got)
	if len(got.Claims) != 0 {
		t.Errorf("expired claim returned: %v", got.Claims)
	}
	call(t, alice, "GET", "/claims?item=flag:new_refund_flow&all=true", nil, &got)
	if len(got.Claims) != 1 {
		t.Errorf("all=true should return the expired claim too")
	}
}

// ---------------------------------------------------------------- gossip

func TestGossipOverHTTP(t *testing.T) {
	clk := &fakeClock{now: t0}
	carol := start(t, clk, Config{Name: "carol"})
	bob := start(t, clk, Config{Name: "bob", Peers: []string{carol.http.URL}})
	alice := start(t, clk, Config{Name: "alice", Peers: []string{bob.http.URL}})
	c := post(t, alice, notReady("v1")).Claim

	gossipOnce(t, alice) // alice → bob
	gossipOnce(t, bob)   // bob → carol
	if !bob.log.Has(c.ID) || !carol.log.Has(c.ID) {
		t.Fatal("the claim should reach carol through bob")
	}
}

func TestGossipLoopConverges(t *testing.T) {
	clk := &fakeClock{now: t0}
	names := []string{"a", "b", "c", "d"}
	nodes := make([]*testNode, len(names))
	for i, name := range names {
		nodes[i] = start(t, clk, Config{Name: name, GossipEvery: 5 * time.Millisecond, Seed: uint64(i)})
	}
	for _, n := range nodes { // full mesh
		for _, p := range nodes {
			if p != n {
				n.cfg.Peers = append(n.cfg.Peers, p.http.URL)
			}
		}
	}
	c := post(t, nodes[0], notReady("v1")).Claim
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, n := range nodes {
		go n.Run(ctx)
	}
	for ctx.Err() == nil {
		all := true
		for _, n := range nodes {
			all = all && n.log.Has(c.ID)
		}
		if all {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the gossip loop did not spread the claim to every node")
}

// ---------------------------------------------------------------- faults

func TestOfflineNode(t *testing.T) {
	clk := &fakeClock{now: t0}
	bob := start(t, clk, Config{Name: "bob"})
	alice := start(t, clk, Config{Name: "alice", Peers: []string{bob.http.URL}})
	post(t, alice, notReady("v1"))

	if code := call(t, alice, "POST", "/admin/faults", map[string]any{"offline": true}, nil); code != http.StatusOK {
		t.Fatalf("set faults: %d", code)
	}
	if code := call(t, alice, "GET", "/claims?item=flag:x", nil, nil); code != http.StatusServiceUnavailable {
		t.Errorf("offline node answered GET /claims with %d", code)
	}
	var h map[string]any
	if call(t, alice, "GET", "/health", nil, &h); h["offline"] != true {
		t.Errorf("health: %v", h)
	}
	gossipOnce(t, alice) // offline: does nothing
	if bob.log.Len() != 0 {
		t.Error("an offline node must not gossip")
	}
	if _, err := bob.self.Round(context.Background(), httpPeer(alice)); err == nil {
		t.Error("syncing with an offline node should fail")
	}
}

func TestDroppedSyncs(t *testing.T) {
	alice := start(t, &fakeClock{now: t0}, Config{Name: "alice"})
	call(t, alice, "POST", "/admin/faults", map[string]any{"drop_rate": 1.0}, nil)
	if code := call(t, alice, "POST", "/sync", map[string]any{"from": "bob", "seen": map[string]int{}}, nil); code != http.StatusServiceUnavailable {
		t.Errorf("dropped sync answered %d", code)
	}
	if code := call(t, alice, "POST", "/admin/faults", map[string]any{"drop_rate": 2.0}, nil); code != http.StatusBadRequest {
		t.Errorf("invalid drop_rate accepted: %d", code)
	}
}

// ---------------------------------------------------------------- decide

// The complete run of spec §4.10: Alice's not_ready reaches Bob while she is
// offline; two code-based ready claims count once under R4, so Bob holds.
func TestDecideSpecExample(t *testing.T) {
	clk := &fakeClock{now: t0}
	bob := start(t, clk, Config{Name: "bob"})
	carol := start(t, clk, Config{Name: "carol", Peers: []string{bob.http.URL}})
	dave := start(t, clk, Config{Name: "dave", Peers: []string{bob.http.URL}})
	alice := start(t, clk, Config{Name: "alice", Peers: []string{carol.http.URL}})

	post(t, alice, notReady("c77e01d"))
	gossipOnce(t, alice) // alice → carol, then alice goes offline
	call(t, alice, "POST", "/admin/faults", map[string]any{"offline": true}, nil)
	post(t, carol, ready(claim.Code))
	post(t, dave, ready(claim.Code))
	gossipOnce(t, carol) // carol → bob (with alice's claim)
	gossipOnce(t, dave)  // dave → bob
	clk.Add(time.Hour)

	decide := func(rule string) DecideResponse {
		var d DecideResponse
		if code := call(t, bob, "POST", "/decide", DecideRequest{Item: "flag:new_refund_flow", Version: "c77e01d", Rule: rule}, &d); code != http.StatusOK {
			t.Fatalf("decide %s: %d", rule, code)
		}
		return d
	}
	if d := decide("R4"); d.Decision != claim.Hold || d.Owner != "alice" {
		t.Errorf("R4: %+v, want hold with owner alice (from her owner_chat claim)", d)
	}
	if d := decide("R1"); d.Decision != claim.Use {
		t.Errorf("R1: %+v, want use (the two copies outvote the owner)", d)
	}
	var e map[string]string
	if code := call(t, bob, "POST", "/decide", DecideRequest{Item: "flag:x", Version: "v", Rule: "R9"}, &e); code != http.StatusBadRequest {
		t.Errorf("unknown rule: %d", code)
	}
}

// ---------------------------------------------------------------- ask (pull)

func TestAskForwardsToTheAssistant(t *testing.T) {
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]string
		_ = json.NewDecoder(r.Body).Decode(&q)
		if r.URL.Path != "/ask" || q["node"] != "alice" || q["question"] == "" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "not_ready", "reason_type": "in_progress", "message": "Not finished, don't enable it.",
		})
	}))
	defer hook.Close()

	clk := &fakeClock{now: t0}
	alice := start(t, clk, Config{Name: "alice", AssistantURL: hook.URL})
	var resp ClaimResponse
	code := call(t, alice, "POST", "/ask", AskRequest{Item: "flag:new_refund_flow", Version: "v1", Question: "Is it done?"}, &resp)
	if code != http.StatusOK || resp.Claim.Published != claim.Pull || resp.Claim.Trigger != claim.Asked ||
		resp.Claim.Status != claim.NotReady || resp.Message == "" {
		t.Fatalf("status %d, %+v", code, resp)
	}

	noHook := start(t, clk, Config{Name: "bob"})
	if code := call(t, noHook, "POST", "/ask", AskRequest{Item: "flag:x", Version: "v"}, nil); code != http.StatusNotImplemented {
		t.Errorf("no assistant: %d", code)
	}
	call(t, alice, "POST", "/admin/faults", map[string]any{"offline": true}, nil)
	if code := call(t, alice, "POST", "/ask", AskRequest{Item: "flag:x", Version: "v"}, nil); code != http.StatusServiceUnavailable {
		t.Errorf("offline owner answered a pull: %d", code)
	}
}

// ---------------------------------------------------------------- board

func TestBoard(t *testing.T) {
	clk := &fakeClock{now: t0}
	board := start(t, clk, Config{Name: "board", Board: true})
	decide := func(version string) claim.Decision {
		var d DecideResponse
		call(t, board, "POST", "/decide", DecideRequest{Item: "flag:new_refund_flow", Version: version, Owner: "alice"}, &d)
		return d.Decision
	}
	if got := decide("c77e01d"); got != claim.Wait {
		t.Errorf("owner forgot the board: %s, want wait", got)
	}
	if code := call(t, board, "POST", "/claims", ready(claim.OwnerChat), nil); code != http.StatusBadRequest {
		t.Errorf("a board write without by: %d", code)
	}
	entry := ready(claim.OwnerChat)
	entry.By = "alice"
	if resp := post(t, board, entry); resp.Claim.MadeBy != "node:alice" {
		t.Fatalf("board entry made by %s", resp.Claim.MadeBy)
	}
	if got := decide("c77e01d"); got != claim.Use {
		t.Errorf("owner says ready: %s", got)
	}
	if got := decide("newer"); got != claim.Wait {
		t.Errorf("entry about another version: %s, want wait", got)
	}
	update := notReady("c77e01d")
	update.By = "alice"
	post(t, board, update)
	if got := decide("c77e01d"); got != claim.Hold {
		t.Errorf("owner's newest entry says not ready: %s", got)
	}
	if code := call(t, board, "POST", "/sync", map[string]any{"from": "x", "seen": map[string]int{}}, nil); code != http.StatusNotFound {
		t.Errorf("the board must not gossip: %d", code)
	}
}

func httpPeer(n *testNode) gossip.HTTPPeer { return gossip.HTTPPeer{URL: n.http.URL} }
