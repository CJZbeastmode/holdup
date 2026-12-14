// Package node is one person's status node: the HTTP API from spec §8.4 on top
// of a claim log, gossip, discovery, the decision rules and fault switches.
// With Config.Board it is the central status board baseline instead (board.go).
package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claim"
	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/discovery"
	"github.com/CJZbeastmode/holdup/go/internal/faults"
	"github.com/CJZbeastmode/holdup/go/internal/gossip"
	"github.com/CJZbeastmode/holdup/go/internal/rules"
)

// Config is everything a node needs besides its log.
type Config struct {
	Name         string        // node name, e.g. alice (node id node:alice)
	Peers        []string      // base URLs of other nodes, for gossip
	Repo         string        // repo checkout for discovery; may be empty
	ClaimTTL     time.Duration // lifetime of claims this node makes
	GossipEvery  time.Duration // time between gossip rounds
	AssistantURL string        // owner's assistant hook for POST /ask; empty = no pull
	Board        bool          // run as the central status board (no gossip)
	Seed         uint64        // for peer choice and dropped messages
	Now          func() time.Time
}

// Server is a running node.
type Server struct {
	cfg    Config
	log    *claimlog.Log
	self   *gossip.Replica
	faults *faults.Switch
	finder discovery.Finder
	client *http.Client

	mu      sync.Mutex
	rng     *rand.Rand
	authors map[string]*gossip.Replica // board mode: one replica per author
}

// New makes a node around a log (in memory or reloaded from a file).
func New(cfg Config, log *claimlog.Log) *Server {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.ClaimTTL == 0 {
		cfg.ClaimTTL = 7 * 24 * time.Hour
	}
	if cfg.GossipEvery == 0 {
		cfg.GossipEvery = 2 * time.Second
	}
	return &Server{
		cfg:     cfg,
		log:     log,
		self:    gossip.NewReplica(cfg.Name, log),
		faults:  faults.New(cfg.Seed),
		finder:  discovery.Finder{Repo: cfg.Repo},
		client:  &http.Client{Timeout: 10 * time.Second},
		rng:     rand.New(rand.NewPCG(cfg.Seed, 1)),
		authors: map[string]*gossip.Replica{},
	}
}

// Handler returns the HTTP API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /owners", s.owners)
	mux.HandleFunc("POST /ask", s.ask)
	mux.HandleFunc("POST /claims", s.postClaim)
	mux.HandleFunc("GET /claims", s.getClaims)
	mux.HandleFunc("POST /sync", s.sync)
	mux.HandleFunc("POST /decide", s.decide)
	mux.HandleFunc("GET /admin/faults", s.getFaults)
	mux.HandleFunc("POST /admin/faults", s.setFaults)
	return s.offlineGuard(mux)
}

// offlineGuard makes an offline node refuse everything but /health and /admin (D9).
func (s *Server) offlineGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.faults.Offline() && r.URL.Path != "/health" && !strings.HasPrefix(r.URL.Path, "/admin/") {
			httpError(w, http.StatusServiceUnavailable, "node is offline")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Run gossips with a random peer every GossipEvery until ctx is done. The
// board doesn't gossip.
func (s *Server) Run(ctx context.Context) {
	if s.cfg.Board || len(s.cfg.Peers) == 0 {
		<-ctx.Done()
		return
	}
	t := time.NewTicker(s.cfg.GossipEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.GossipOnce(ctx); err != nil {
				slog.Debug("gossip", "node", s.cfg.Name, "err", err)
			}
		}
	}
}

// GossipOnce runs one anti-entropy round with a random peer, unless the node
// is offline or the fault switch drops it.
func (s *Server) GossipOnce(ctx context.Context) error {
	if s.faults.Offline() || len(s.cfg.Peers) == 0 {
		return nil
	}
	s.mu.Lock()
	url := s.cfg.Peers[s.rng.IntN(len(s.cfg.Peers))]
	s.mu.Unlock()
	if s.faults.Drop() {
		return nil
	}
	if err := s.faults.Delay(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.self.Round(ctx, gossip.HTTPPeer{URL: url, Client: s.client})
	return err
}

// ---------------------------------------------------------------- handlers

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name": s.cfg.Name, "board": s.cfg.Board, "offline": s.faults.Offline(), "claims": s.log.Len(),
	})
}

func (s *Server) owners(w http.ResponseWriter, r *http.Request) {
	item := claim.Item(r.URL.Query().Get("item"))
	if item == "" {
		httpError(w, http.StatusBadRequest, "item is required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item, "owners": s.finder.Owners(item, s.log.ForItem(item))})
}

// ClaimRequest is the body of POST /claims: what an assistant says. The node
// fills in id, clock, maker and times (decision 1 of the phase 2 plan).
type ClaimRequest struct {
	Item        claim.Item       `json:"item"`
	Version     string           `json:"version"`
	Status      claim.Status     `json:"status"`
	ReasonType  claim.ReasonType `json:"reason_type,omitempty"`
	Reason      string           `json:"reason,omitempty"`
	BasedOn     claim.BasedOn    `json:"based_on"`
	DerivedFrom []string         `json:"derived_from,omitempty"`
	Trigger     claim.Trigger    `json:"trigger,omitempty"`
	Published   claim.Published  `json:"published,omitempty"` // default push
	By          string           `json:"by,omitempty"`        // board mode: who writes
}

// ClaimResponse says which claim stands and whether a new one was written.
type ClaimResponse struct {
	Claim   claim.Claim `json:"claim"`
	Written bool        `json:"written"`
	Message string      `json:"message,omitempty"` // POST /ask: the assistant's reply
}

func (s *Server) postClaim(w http.ResponseWriter, r *http.Request) {
	var req ClaimRequest
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := s.write(req)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	status := http.StatusOK
	if resp.Written {
		status = http.StatusCreated
	}
	writeJSON(w, status, resp)
}

// write turns a request into a claim by this node (or, on the board, by its
// author). D10: if the maker's newest claim on the item is unexpired and says
// the same about the same version, nothing new is written, except renewals.
func (s *Server) write(req ClaimRequest) (ClaimResponse, error) {
	if len(req.Reason) > 200 {
		return ClaimResponse{}, errors.New("reason is longer than 200 characters")
	}
	maker, err := s.replicaFor(req.By)
	if err != nil {
		return ClaimResponse{}, err
	}
	now := s.cfg.Now()
	if last, ok := s.newestBy(req.Item, maker.Name); ok && req.Trigger != claim.BeforeExpiry &&
		!last.Expired(now) && last.Status == req.Status && last.AboutVersion == req.Version {
		return ClaimResponse{Claim: last}, nil
	}
	if req.Published == "" {
		req.Published = claim.Push
	}
	c, err := maker.Make(claim.Claim{
		Item: req.Item, AboutVersion: req.Version, Status: req.Status, ReasonType: req.ReasonType,
		Reason: req.Reason, BasedOn: req.BasedOn, DerivedFrom: req.DerivedFrom,
		Published: req.Published, Trigger: req.Trigger, MadeAt: now, ExpiresAt: now.Add(s.cfg.ClaimTTL),
	})
	if err != nil {
		return ClaimResponse{}, err
	}
	return ClaimResponse{Claim: c, Written: true}, nil
}

// newestBy returns the newest claim on item made by the named node.
func (s *Server) newestBy(item claim.Item, name string) (claim.Claim, bool) {
	var best claim.Claim
	found := false
	for _, c := range s.log.ForItem(item) {
		if c.MadeBy.Name() == name && (!found || c.Seq() > best.Seq()) {
			best, found = c, true
		}
	}
	return best, found
}

func (s *Server) getClaims(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	item := claim.Item(q.Get("item"))
	if item == "" {
		httpError(w, http.StatusBadRequest, "item is required")
		return
	}
	now := s.cfg.Now()
	out := []claim.Claim{}
	for _, c := range s.log.ForItem(item) {
		if q.Get("all") == "true" || !c.Expired(now) {
			out = append(out, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"claims": out})
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Board {
		httpError(w, http.StatusNotFound, "the board doesn't gossip")
		return
	}
	if s.faults.Drop() {
		httpError(w, http.StatusServiceUnavailable, "message dropped (fault)")
		return
	}
	if err := s.faults.Delay(r.Context()); err != nil {
		return
	}
	var m gossip.Message
	if !readJSON(w, r, &m) {
		return
	}
	reply, err := s.self.Handle(m)
	if err != nil {
		slog.Warn("sync: skipped invalid claims", "node", s.cfg.Name, "from", m.From, "err", err)
	}
	writeJSON(w, http.StatusOK, reply)
}

// DecideRequest is the body of POST /decide.
type DecideRequest struct {
	Item             claim.Item `json:"item"`
	Version          string     `json:"version"`
	Rule             string     `json:"rule"` // R1–R5; ignored by the board
	K                int        `json:"k,omitempty"`
	OwnerSaidIsOwner bool       `json:"owner_said_is_owner,omitempty"`
	Owner            string     `json:"owner,omitempty"` // skip discovery
}

// DecideResponse is the rule's result plus the owner it used.
type DecideResponse struct {
	Decision claim.Decision    `json:"decision"`
	Used     []string          `json:"used"`
	Reason   string            `json:"reason"`
	Owner    string            `json:"owner"`
	Owners   []discovery.Owner `json:"owners"` // every candidate discovery found
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var req DecideRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Item == "" || req.Version == "" {
		httpError(w, http.StatusBadRequest, "item and version are required")
		return
	}
	claims := s.log.ForItem(req.Item)
	owners := s.finder.Owners(req.Item, claims)
	owner := req.Owner
	if owner == "" && len(owners) > 0 {
		owner = owners[0].Person // first source wins; all candidates are returned
	}
	in := rules.Input{
		Item: req.Item, Version: req.Version, Owner: claim.NodeID("node:" + owner), Now: s.cfg.Now(),
		Claims: claims, Params: rules.Params{K: req.K, OwnerSaidIsOwner: req.OwnerSaidIsOwner},
	}
	var res rules.Result
	if s.cfg.Board {
		res = boardDecision(in)
	} else {
		rule, ok := rules.Get(req.Rule)
		if !ok {
			httpError(w, http.StatusBadRequest, fmt.Sprintf("unknown rule %q (want one of %v)", req.Rule, rules.Names))
			return
		}
		res = rule(in)
	}
	if res.Used == nil {
		res.Used = []string{}
	}
	if owners == nil {
		owners = []discovery.Owner{}
	}
	writeJSON(w, http.StatusOK, DecideResponse{Decision: res.Decision, Used: res.Used, Reason: res.Reason, Owner: owner, Owners: owners})
}

// AskRequest is the body of POST /ask (pull).
type AskRequest struct {
	Item     claim.Item `json:"item"`
	Version  string     `json:"version"`
	Question string     `json:"question"`
}

// hookAnswer is what the owner's assistant hook returns.
type hookAnswer struct {
	Status     claim.Status     `json:"status"`
	ReasonType claim.ReasonType `json:"reason_type,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Message    string           `json:"message,omitempty"`
}

// ask forwards a question to this node's owner's assistant and records its
// answer as a pull claim. Fails when the node is offline (offlineGuard) or has
// no assistant: pull needs the owner's side to be reachable.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AssistantURL == "" || s.cfg.Board {
		httpError(w, http.StatusNotImplemented, "this node has no assistant to ask")
		return
	}
	var req AskRequest
	if !readJSON(w, r, &req) {
		return
	}
	body, _ := json.Marshal(map[string]any{"node": s.cfg.Name, "item": req.Item, "version": req.Version, "question": req.Question})
	hreq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(s.cfg.AssistantURL, "/")+"/ask", bytes.NewReader(body))
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hreq.Header.Set("Content-Type", "application/json")
	hresp, err := s.client.Do(hreq)
	if err != nil {
		httpError(w, http.StatusBadGateway, "assistant: "+err.Error())
		return
	}
	defer func() { _ = hresp.Body.Close() }()
	var a hookAnswer
	if hresp.StatusCode != http.StatusOK || json.NewDecoder(hresp.Body).Decode(&a) != nil {
		httpError(w, http.StatusBadGateway, "assistant gave no valid answer ("+hresp.Status+")")
		return
	}
	resp, err := s.write(ClaimRequest{
		Item: req.Item, Version: req.Version, Status: a.Status, ReasonType: a.ReasonType, Reason: a.Reason,
		BasedOn: claim.OwnerChat, Trigger: claim.Asked, Published: claim.Pull,
	})
	if err != nil {
		httpError(w, http.StatusBadGateway, "assistant answer is not a valid claim: "+err.Error())
		return
	}
	resp.Message = a.Message
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) getFaults(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.faults.Get())
}

func (s *Server) setFaults(w http.ResponseWriter, r *http.Request) {
	var f faults.Settings
	if !readJSON(w, r, &f) {
		return
	}
	if err := s.faults.Set(f); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// ---------------------------------------------------------------- helpers

// replicaFor returns the replica that makes a claim: the node itself, or on the
// board, the named author.
func (s *Server) replicaFor(by string) (*gossip.Replica, error) {
	if !s.cfg.Board {
		if by != "" && by != s.cfg.Name {
			return nil, fmt.Errorf("by = %q: a node only writes its own claims", by)
		}
		return s.self, nil
	}
	if by == "" {
		return nil, errors.New("the board needs by: who is writing")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.authors[by]; ok {
		return r, nil
	}
	r := gossip.NewReplica(by, s.log)
	s.authors[by] = r
	return r, nil
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write response", "err", err)
	}
}

func httpError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
