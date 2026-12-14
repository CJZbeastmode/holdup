// Command node runs one person's status node: the HTTP API from spec §8.4,
// gossiping with its peers. With --board it runs the central status board
// baseline instead (no gossip).
//
//	node --name alice --addr :8080 --peers http://bob:8080,http://carol:8080 --repo ./repo
//	node --name board --board --addr :8090
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/claimlog"
	"github.com/CJZbeastmode/holdup/go/internal/node"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "node:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		name      = flag.String("name", "", "node name, e.g. alice (required)")
		addr      = flag.String("addr", ":8080", "listen address")
		data      = flag.String("data", "", "claim log file (default data/<name>.jsonl)")
		peers     = flag.String("peers", "", "comma-separated peer base URLs")
		repo      = flag.String("repo", "", "repo checkout for owner discovery")
		every     = flag.Duration("gossip-every", 2*time.Second, "time between gossip rounds")
		ttl       = flag.Duration("claim-ttl", 7*24*time.Hour, "lifetime of claims this node makes")
		assistant = flag.String("assistant-url", "", "owner's assistant hook for POST /ask")
		board     = flag.Bool("board", false, "run as the central status board")
		seed      = flag.Uint64("seed", 1, "seed for peer choice and dropped messages")
		verbose   = flag.Bool("v", false, "debug logging")
	)
	flag.Parse()
	if *name == "" {
		return errors.New("--name is required")
	}
	if *verbose {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	if *data == "" {
		*data = filepath.Join("data", *name+".jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(*data), 0o755); err != nil {
		return err
	}
	log, err := claimlog.Open(*data)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()

	var peerList []string
	for _, p := range strings.Split(*peers, ",") {
		if p = strings.TrimSpace(p); p != "" {
			peerList = append(peerList, p)
		}
	}
	srv := node.New(node.Config{
		Name: *name, Peers: peerList, Repo: *repo, ClaimTTL: *ttl, GossipEvery: *every,
		AssistantURL: *assistant, Board: *board, Seed: *seed,
	}, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	httpSrv := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go srv.Run(ctx)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdown)
	}()

	slog.Info("node up", "name", *name, "addr", *addr, "board", *board, "peers", len(peerList), "claims", log.Len(), "data", *data)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
