"""Summarize simulator CSVs: decision tables, rates and breaking points.

Usage (from py/):
    uv run python -m privstatus.analysis.sim_summary ../results/sq2-copies.csv
    uv run python -m privstatus.analysis.sim_summary ../results/x.csv --where owner_fault=correct

Metrics follow D6:
- wrong go-ahead rate = use on not_ready / not_ready cases
- wrong hold rate     = hold on ready / ready cases
- wait rate           = wait / all cases
- every rate with count, denominator and a 95% bootstrap interval
Breaking point (per rule): along the swept parameter (--x), the largest value up
to which the wrong go-ahead rate stays at or below --limit.
"""

from __future__ import annotations

import argparse
import csv
from collections import defaultdict
from pathlib import Path

from privstatus.eval.stats import Table, fmt_rate

# Columns that identify a decision rather than a setting.
NON_SETTING = {
    "experiment",
    "point",
    "trial",
    "seed",
    "rule",
    "k",
    "owner_said_is_owner",
    "true_status",
    "decision",
    "n_used",
    "owner_fault",
    "owner_claims",
    "owner_claim_arrived_h",
    "owner_claim_converged_h",
}


def load(path: Path, where: dict[str, str]) -> list[dict[str, str]]:
    with path.open() as f:
        rows = [r for r in csv.DictReader(f) if all(r.get(k) == v for k, v in where.items())]
    if not rows:
        raise SystemExit(f"{path}: no rows (filter {where})")
    return rows


def varied_settings(rows: list[dict[str, str]]) -> list[str]:
    cols = [c for c in rows[0] if c not in NON_SETTING]
    return sorted(c for c in cols if len({r[c] for r in rows}) > 1)


def as_num(v: str) -> float | str:
    try:
        return float(v)
    except ValueError:
        return v


def summarize(rows: list[dict[str, str]], x: str | None, limit: float) -> str:
    varied = varied_settings(rows)
    if x is None and varied:
        x = varied[0]
    panels = [c for c in varied if c != x]

    tables: dict[tuple, Table] = defaultdict(Table)
    for r in rows:
        run = (r["rule"], r["k"], r["owner_said_is_owner"])
        panel = tuple(r[c] for c in panels)
        xv = r[x] if x else ""
        tables[(panel, run, xv)].add(r["true_status"], r["decision"])

    out: list[str] = []
    for panel in sorted({key[0] for key in tables}, key=lambda p: tuple(map(as_num, p))):
        if panels:
            out.append("\n## " + ", ".join(f"{c}={v}" for c, v in zip(panels, panel, strict=True)))
        runs = sorted({key[1] for key in tables if key[0] == panel})
        xs = sorted({key[2] for key in tables if key[0] == panel}, key=as_num)
        out.append(
            f"\n{'rule':<4} {'k':>2} {x or '':>18}  {'wrong go-ahead (use | not_ready)':<34}"
            f" {'wrong hold (hold | ready)':<34} wait"
        )
        breaking: dict[tuple, str] = {}
        for run in runs:
            ok_up_to: str | None = None
            failed = False
            for xv in xs:
                t = tables.get((panel, run, xv))
                if t is None:
                    continue
                k, n = t.wrong_go_ahead()
                out.append(
                    f"{run[0]:<4} {run[1]:>2} {xv:>18}  {fmt_rate(k, n):<34}"
                    f" {fmt_rate(*t.wrong_hold()):<34} {fmt_rate(*t.wait())}"
                )
                if not failed and n and k / n <= limit:
                    ok_up_to = xv
                elif n:
                    failed = True
            breaking[run] = (
                "none" if ok_up_to is None else (f">= {xs[-1]}" if not failed else ok_up_to)
            )
        if x:
            out.append(f"\nBreaking point along {x} (wrong go-ahead <= {limit:.0%}):")
            for run, bp in breaking.items():
                out.append(f"  {run[0]} k={run[1]} owner_said_is_owner={run[2]}: {bp}")
    return "\n".join(out)


def convergence(rows: list[dict[str, str]]) -> str:
    """Convergence time per setting: rounds (hours) from the owner's last claim until
    every online node held it. One value per trial (rows repeat per rule run)."""
    if "owner_claim_converged_h" not in rows[0]:
        return ""
    varied = varied_settings(rows)
    trials: dict[tuple, dict[tuple, str]] = defaultdict(dict)
    for r in rows:
        key = tuple(r[c] for c in varied)
        trials[key][(r["point"], r["trial"])] = r["owner_claim_converged_h"]
    out = [
        "\nConvergence (rounds until every online node holds the owner's last claim)",
        f"{', '.join(varied) or 'setting':<30} {'n':>6} {'median':>7} {'p90':>5} {'max':>5}  never",
    ]
    for key in sorted(trials, key=lambda k: tuple(map(as_num, k))):
        vals = list(trials[key].values())
        hs = sorted(float(v) for v in vals if v != "")
        never = len(vals) - len(hs)
        label = ", ".join(key) or "all"
        if hs:
            med, p90 = hs[len(hs) // 2], hs[min(len(hs) - 1, int(0.9 * len(hs)))]
            stats = f"{med:>7g} {p90:>5g} {hs[-1]:>5g}"
        else:
            stats = f"{'—':>7} {'—':>5} {'—':>5}"
        out.append(f"{label:<30} {len(vals):>6} {stats}  {fmt_rate(never, len(vals))}")
    return "\n".join(out)


def main(argv: list[str] | None = None) -> None:
    ap = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    ap.add_argument("csv", nargs="+", type=Path)
    ap.add_argument(
        "--x", help="swept setting to compute breaking points along (default: first varied)"
    )
    ap.add_argument("--limit", type=float, default=0.01, help="wrong go-ahead limit (default 0.01)")
    ap.add_argument("--where", action="append", default=[], help="filter, e.g. owner_fault=correct")
    args = ap.parse_args(argv)
    where = dict(w.split("=", 1) for w in args.where)
    for path in args.csv:
        rows = load(path, where)
        title = (
            f"# {rows[0]['experiment']} ({len(rows)} rows"
            + (f", where {where}" if where else "")
            + ")"
        )
        print(title)
        print(summarize(rows, args.x, args.limit))
        print(convergence(rows))
        print()


if __name__ == "__main__":
    main()
