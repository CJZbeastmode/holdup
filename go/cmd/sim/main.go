// Command sim runs one experiment config through the simulator and writes raw
// decision rows to <out>/<name>.csv. Metrics are computed afterwards by
// py/privstatus/analysis/sim_summary.py (D6).
//
//	go run ./cmd/sim -config ../experiments/sq2-copies.json -out ../results
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CJZbeastmode/holdup/go/internal/sim"
)

func main() {
	config := flag.String("config", "", "experiment config (JSON), e.g. ../experiments/sq2-copies.json")
	out := flag.String("out", "../results", "output directory")
	flag.Parse()
	if *config == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*config, *out); err != nil {
		fmt.Fprintln(os.Stderr, "sim:", err)
		os.Exit(1)
	}
}

func run(configPath, outDir string) error {
	c, err := sim.LoadConfig(configPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(outDir, c.Name+".csv")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	start := time.Now()
	rows, err := sim.RunConfig(c, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "sim: %s: %d rows → %s (%s)\n", c.Name, rows, path, time.Since(start).Round(time.Millisecond))
	return nil
}
