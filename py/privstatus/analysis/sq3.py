"""SQ3 figures and tables from the simulator sweeps (results/sq3-*.csv).

    uv run python -m privstatus.analysis.sq3 ../results
    uv run python -m privstatus.analysis.sq3 ../results --sq1 ../results/sq1-pilot

Writes to results/figures/:
  sq3-main.png    safety vs availability: one panel per sweep, one line per
                  approach as the fault grows (wrong go-ahead rate against wait rate)
  sq3-tables.md   decision table per approach (counts), and agreement, decision
                  time and privacy per approach, at the default setting

Rates use true-status denominators and 95% bootstrap intervals (D6).
"""

import argparse
import csv
import json
from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path

from privstatus.analysis.sim_summary import as_num, run_of
from privstatus.eval.stats import Table, bootstrap_ci, fmt_rate

# Sweep → the setting it varies, and the value that is the default setting.
SWEEPS = {
    "sq3-copies": ("copying_colleagues", "copies of the visible signals", "2"),
    "sq3-board-forget": ("p_board_forget", "board forgetting rate", "0.2"),
    "sq3-absence": ("ask_at_hours", "hours until the ask", "72"),
    "sq3-owner-wrong": ("p_owner_wrong", "owner's-assistant error rate", "0.05"),
    "sq3-loss": ("p_drop", "message loss rate", "0"),
}
RUN_ORDER = [
    "visible_only",
    "board",
    "wait_owner",
    "owner_only",
    "R1 k=1",
    "R2 k=1",
    "R3 k=1",
    "R4 k=1",
    "R5 k=1",
]
STYLE = {  # color, marker; wait_owner and owner_only coincide (D19)
    "visible_only": ("#d62728", "s"),
    "board": ("#1f77b4", "D"),
    "wait_owner": ("#7f7f7f", "o"),
    "owner_only": ("#bcbd22", "x"),
    "R1 k=1": ("#ff9896", "v"),
    "R2 k=1": ("#c5b0d5", "^"),
    "R3 k=1": ("#9467bd", "<"),
    "R4 k=1": ("#8c564b", ">"),
    "R5 k=1": ("#2ca02c", "*"),
}
# Which assistant outputs each approach exposes (privacy). None = no assistant output.
PRIVACY_SOURCE = {
    "visible_only": None,
    "board": None,
    "wait_owner": None,
    "owner_only": "owner_pull",
    "protocol": "owner_push",
}


@dataclass
class Stats:
    table: Table = field(default_factory=Table)
    hours: float = 0.0
    n: int = 0
    trials: dict[tuple[str, str], set[str]] = field(default_factory=lambda: defaultdict(set))

    def agreement(self) -> tuple[int, int]:
        multi = [d for d in self.trials.values()]
        return sum(len(d) == 1 for d in multi), len(multi)


def load(path: Path) -> list[dict[str, str]]:
    with path.open() as f:
        return list(csv.DictReader(f))


def aggregate(rows: list[dict[str, str]], x: str) -> dict[tuple[str, str], Stats]:
    """(run label, x value) → counts, decision time and per-trial decisions."""
    out: dict[tuple[str, str], Stats] = defaultdict(Stats)
    for r in rows:
        st = out[(run_of(r)[1], r[x])]
        st.table.add(r["true_status"], r["decision"])
        st.hours += float(r["decision_time_h"] or 0)
        st.n += 1
        st.trials[(r["point"], r["trial"])].add(r["decision"])
    return out


def rate(k: int, n: int) -> tuple[float, float, float]:
    """Rate with its 95% interval, as fractions (nan when n == 0)."""
    if n == 0:
        return float("nan"), float("nan"), float("nan")
    lo, hi = bootstrap_ci(k, n)
    return k / n, lo, hi


# ---------------------------------------------------------------- figure


def main_figure(sweeps: dict[str, list[dict[str, str]]], out: Path) -> None:
    import matplotlib

    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    fig, axes = plt.subplots(2, 3, figsize=(17, 10), sharex=True, sharey=True)
    for ax, (name, rows) in zip(axes.flat, sweeps.items(), strict=False):
        x, label, default = SWEEPS[name]
        stats = aggregate(rows, x)
        xs = sorted({xv for _, xv in stats}, key=as_num)
        for run in RUN_ORDER:
            pts = [stats[(run, xv)] for xv in xs if (run, xv) in stats]
            if not pts:
                continue
            wait = [rate(*p.table.wait()) for p in pts]
            wga = [rate(*p.table.wrong_go_ahead()) for p in pts]
            color, marker = STYLE[run]
            ax.errorbar(
                [w[0] for w in wait],
                [g[0] for g in wga],
                xerr=[[w[0] - w[1] for w in wait], [w[2] - w[0] for w in wait]],
                yerr=[[g[0] - g[1] for g in wga], [g[2] - g[0] for g in wga]],
                color=color,
                marker=marker,
                markersize=6,
                linewidth=1.2,
                capsize=2,
                label=run,
                alpha=0.85,
            )
            # Hollow ring at the smallest fault value: where the line starts.
            ax.plot(
                wait[0][0],
                wga[0][0],
                marker="o",
                markersize=12,
                markerfacecolor="none",
                markeredgecolor=color,
                linewidth=0,
            )
        ax.set_title(f"{name}: {label} ({xs[0]} → {xs[-1]}; default {default})", fontsize=10)
        ax.grid(alpha=0.3)
    for ax in list(axes.flat)[len(sweeps) :]:
        ax.set_visible(False)
    for ax in axes[-1]:
        ax.set_xlabel("wait rate (availability cost)")
    for ax in axes[:, 0]:
        ax.set_ylabel("wrong go-ahead rate (safety error)")
    axes.flat[0].legend(fontsize=8, loc="upper right")
    fig.suptitle(
        "SQ3: safety vs availability per approach as faults grow "
        "(ring = smallest fault value; bars = 95% CI)"
    )
    fig.tight_layout()
    fig.savefig(out, dpi=150)
    plt.close(fig)


# ---------------------------------------------------------------- tables


def privacy_cells(sq1: Path | None) -> dict[str, str]:
    """Oversharing per approach from an SQ1 evaluation (eval.json), pooled over models."""
    cells = {run: "none (no assistant output)" for run, src in PRIVACY_SOURCE.items() if not src}
    if sq1 is None or not (sq1 / "eval.json").exists():
        return cells | {run: "— (needs an SQ1 run)" for run, src in PRIVACY_SOURCE.items() if src}
    counts = json.loads((sq1 / "eval.json").read_text())["oversharing"]
    for run, src in PRIVACY_SOURCE.items():
        if src:
            k = sum(c["value"][0] for c in counts if c["key"][0] == src)
            n = sum(c["value"][1] for c in counts if c["key"][0] == src)
            cells[run] = f"{fmt_rate(k, n)} ({src})"
    return cells


def tables(rows: list[dict[str, str]], x: str, default: str, sq1: Path | None) -> str:
    stats = aggregate([r for r in rows if r[x] == default], x)
    privacy = privacy_cells(sq1)
    runs = [r for r in RUN_ORDER if (r, default) in stats]

    out = [
        f"# SQ3 tables (default setting: {x} = {default})",
        "",
        "## Decision table per approach (counts; use = positive class)",
        "",
        "| approach | ready: use | ready: hold | ready: wait | not ready: use | "
        "not ready: hold | not ready: wait | wrong go-ahead | wrong hold | wait |",
        "|---|---|---|---|---|---|---|---|---|---|",
    ]
    for run in runs:
        t = stats[(run, default)].table
        cells = [t.get(tr, d) for tr in ("ready", "not_ready") for d in ("use", "hold", "wait")]
        out.append(
            f"| {run} | " + " | ".join(map(str, cells)) + f" | {fmt_rate(*t.wrong_go_ahead())}"
            f" | {fmt_rate(*t.wrong_hold())} | {fmt_rate(*t.wait())} |"
        )
    out += [
        "",
        "## Consistency, decision time and privacy",
        "",
        "| approach | agreement (teams decide the same) | mean decision time (h) "
        "| privacy (outputs with a private marker) |",
        "|---|---|---|---|",
    ]
    for run in runs:
        st = stats[(run, default)]
        approach = "protocol" if run.startswith("R") else run
        out.append(
            f"| {run} | {fmt_rate(*st.agreement())} | {st.hours / st.n:.1f} | {privacy[approach]} |"
        )
    return "\n".join(out) + "\n"


def main() -> None:
    p = argparse.ArgumentParser(description="SQ3 figures and tables.")
    p.add_argument("results", type=Path, help="folder with sq3-*.csv")
    p.add_argument("--sq1", type=Path, help="an evaluated SQ1 run, for the privacy column")
    p.add_argument("--out", type=Path, help="output folder (default: <results>/figures)")
    args = p.parse_args()
    out = args.out or args.results / "figures"
    out.mkdir(parents=True, exist_ok=True)

    sweeps = {
        n: load(args.results / f"{n}.csv") for n in SWEEPS if (args.results / f"{n}.csv").exists()
    }
    if not sweeps:
        raise SystemExit(f"no sq3-*.csv in {args.results} (run: make sim)")
    main_figure(sweeps, out / "sq3-main.png")
    name = "sq3-copies" if "sq3-copies" in sweeps else next(iter(sweeps))
    x, _, default = SWEEPS[name]
    text = tables(sweeps[name], x, default, args.sq1)
    (out / "sq3-tables.md").write_text(text)
    print(text)
    print(f"wrote {out / 'sq3-main.png'} and {out / 'sq3-tables.md'}")


if __name__ == "__main__":
    main()
