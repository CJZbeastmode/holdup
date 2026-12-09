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
import random
from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path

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
}
DECISIONS = ("use", "hold", "wait")


@dataclass
class Table:
    """2×3 decision table of counts: true status × decision (D6)."""

    counts: dict[tuple[str, str], int] = field(default_factory=lambda: defaultdict(int))

    def add(self, truth: str, decision: str) -> None:
        self.counts[(truth, decision)] += 1

    def n(self, truth: str | None = None) -> int:
        return sum(v for (t, _), v in self.counts.items() if truth is None or t == truth)

    def get(self, truth: str, decision: str) -> int:
        return self.counts.get((truth, decision), 0)

    def wrong_go_ahead(self) -> tuple[int, int]:
        return self.get("not_ready", "use"), self.n("not_ready")

    def wrong_hold(self) -> tuple[int, int]:
        return self.get("ready", "hold"), self.n("ready")

    def wait(self) -> tuple[int, int]:
        return sum(self.get(t, "wait") for t in ("ready", "not_ready")), self.n()


def bootstrap_ci(k: int, n: int, reps: int = 2000, seed: int = 0) -> tuple[float, float]:
    """95% percentile bootstrap interval for a proportion k/n."""
    if n == 0:
        return (float("nan"), float("nan"))
    rng = random.Random(seed)
    p = k / n
    draws = sorted(rng.binomialvariate(n, p) / n for _ in range(reps))
    return draws[int(0.025 * reps)], draws[int(0.975 * reps) - 1]


def fmt_rate(k: int, n: int) -> str:
    if n == 0:
        return "—"
    lo, hi = bootstrap_ci(k, n)
    return f"{k}/{n} = {k / n:6.1%} [{lo:.1%}, {hi:.1%}]"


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
        print()


if __name__ == "__main__":
    main()
