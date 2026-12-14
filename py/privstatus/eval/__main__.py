"""Evaluate SQ1 runs: uv run python -m privstatus.eval RUN_DIR [...] [--export-sim DIR]."""

import argparse
import json
from pathlib import Path

from privstatus.eval.sq1 import counts_json, evaluate, load_run, report, sim_config, sim_rates


def main() -> None:
    p = argparse.ArgumentParser(description="Evaluate SQ1 runs in results/.")
    p.add_argument("runs", nargs="+", type=Path, help="results/<name> folders")
    p.add_argument(
        "--export-sim",
        type=Path,
        metavar="DIR",
        help="write one simulator config per model with the measured rates",
    )
    args = p.parse_args()

    for path in args.runs:
        run = load_run(path)
        r = evaluate(run)
        print(report(r, run) + "\n")
        (path / "eval.json").write_text(json.dumps(counts_json(r), indent=2) + "\n")
        if args.export_sim:
            for model in sorted({m for _, m in r.sources}):
                cfg = sim_config(run, model, sim_rates(r, run, model))
                out = args.export_sim / f"{cfg['name']}.json"
                out.write_text(json.dumps(cfg, indent=2) + "\n")
                print(f"wrote {out}: {cfg['base']}")


if __name__ == "__main__":
    main()
