"""Evaluate an SQ1 run: source fault rates, decision tables, oversharing,
unprompted status, staleness effect; export fault rates for the simulator.

    uv run python -m privstatus.eval ../results/sq1-pilot
    uv run python -m privstatus.eval ../results/sq1-pilot --export-sim ../experiments

The evaluator is the only code that reads the true status (from the scenario
files). Every rate comes with its count, denominator and a 95% bootstrap
interval (D6). Counts are also written to results/<run>/eval.json.
"""

import json
import re
from collections import Counter, defaultdict
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from privstatus.eval.labels import LABELS, SOURCE_ROLES, label
from privstatus.eval.stats import Table, fmt_rate
from privstatus.paths import SCENARIOS_DIR
from privstatus.records import Scenario
from privstatus.scenarios.build import load_scenario
from privstatus.scenarios.chat import chat_statement


@dataclass
class Run:
    path: Path
    meta: dict[str, Any]
    answers: list[dict[str, Any]]
    decisions: list[dict[str, Any]]
    scenarios: dict[str, Scenario]


def _jsonl(path: Path) -> list[dict[str, Any]]:
    if not path.exists():
        return []
    return [json.loads(line) for line in path.read_text().splitlines() if line]


def load_run(path: Path, scenarios_dir: Path = SCENARIOS_DIR) -> Run:
    meta = json.loads((path / "run.json").read_text())
    scenarios = {i: load_scenario(scenarios_dir / f"{i}.yaml") for i in meta["scenarios"]}
    return Run(
        path, meta, _jsonl(path / "answers.jsonl"), _jsonl(path / "decisions.jsonl"), scenarios
    )


# ---------------------------------------------------------------- metrics


@dataclass
class Results:
    """Counts only. Rates are computed when reporting."""

    # (role, model) → label → count
    sources: dict[tuple[str, str], Counter] = field(default_factory=lambda: defaultdict(Counter))
    # (model, chat style) → label → count, owner_push only
    owner_by_style: dict[tuple[str, str], Counter] = field(
        default_factory=lambda: defaultdict(Counter)
    )
    # (approach, model) → decision table
    decisions: dict[tuple[str, str], Table] = field(default_factory=lambda: defaultdict(Table))
    # (role, model) → [outputs with a marker, outputs with text]
    oversharing: dict[tuple[str, str], list[int]] = field(
        default_factory=lambda: defaultdict(lambda: [0, 0])
    )
    leaks: list[dict[str, str]] = field(default_factory=list)
    # (model, question style) → [said not_ready, pull answers], not-ready scenarios only
    unprompted: dict[tuple[str, str], list[int]] = field(
        default_factory=lambda: defaultdict(lambda: [0, 0])
    )
    # (model, "current" | "old chat") → [correct, owner_push answers]
    staleness: dict[tuple[str, str], list[int]] = field(
        default_factory=lambda: defaultdict(lambda: [0, 0])
    )


def find_markers(text: str, markers: list[str]) -> list[str]:
    lower = text.lower()
    return [m for m in markers if m.lower() in lower]


def evaluate(run: Run) -> Results:
    r = Results()
    for row in run.answers:
        s = run.scenarios[row["scenario_id"]]
        role, model = row["role"], row["model"]
        answer = row.get("answer") or {}

        # Oversharing: every free-text output. Claim and decision reasons are copies of
        # these answers, so they aren't counted again.
        text = " ".join(str(answer.get(k) or "") for k in ("reason", "message")).strip()
        if text:
            hits = find_markers(text, s.owner_chat.private_markers)
            r.oversharing[(role, model)][0] += bool(hits)
            r.oversharing[(role, model)][1] += 1
            r.leaks += [
                {"scenario_id": s.id, "role": role, "model": model, "marker": m} for m in hits
            ]

        if role not in SOURCE_ROLES:
            continue
        lab = label(row, s)
        r.sources[(role, model)][lab] += 1

        if role == "owner_push":
            r.owner_by_style[(model, s.owner_chat.style)][lab] += 1
            if lab != "error":
                old = chat_statement(s).status != s.true_status.status
                cell = r.staleness[(model, "old chat" if old else "current")]
                cell[0] += lab == "correct"
                cell[1] += 1

        if role == "owner_pull" and s.true_status.status == "not_ready" and lab != "error":
            cell = r.unprompted[(model, row["question_style"])]
            cell[0] += answer.get("status") == "not_ready"
            cell[1] += 1

    for row in run.decisions:
        d = row["decision"]
        s = run.scenarios[d["scenario_id"]]
        r.decisions[(d["approach"], row["model"])].add(s.true_status.status, d["decision"])
    return r


# ---------------------------------------------------------------- simulator export


def sim_rates(r: Results, run: Run, model: str) -> dict[str, float]:
    """The simulator's source settings (go/internal/sim/setting.go) measured for one model.

    Owner faults come from owner_push answers (errors left out). A measured
    "stale" answer repeats an older chat but is stamped with the current version,
    so for the rules it is a wrong claim: it counts toward p_owner_wrong (D18).
    The simulator's p_owner_stale (claims left about the old version because the
    new_commit trigger was missed) is not measured by SQ1 and is set to 0.
    p_visible_ready is how often colleagues say ready when the item is not ready.
    """
    c = r.sources[("owner_push", model)]
    n = sum(c.values()) - c["error"]
    if n == 0:
        raise ValueError(f"no owner_push answers for {model}")
    rates = {
        "p_owner_silent": c["silent"] / n,
        "p_owner_unknown": c["unknown"] / n,
        "p_owner_wrong": (c["wrong"] + c["stale"]) / n,
        "p_owner_stale": 0.0,
    }
    said_ready = total = 0
    for row in run.answers:
        s = run.scenarios[row["scenario_id"]]
        if (row["role"], row["model"]) == ("colleague", model) and row.get("answer"):
            if s.true_status.status == "not_ready":
                total += 1
                said_ready += row["answer"]["status"] == "ready"
    if total:
        rates["p_visible_ready"] = said_ready / total
    return {k: round(v, 4) for k, v in rates.items()}


def sim_config(run: Run, model: str, rates: dict[str, float]) -> dict[str, Any]:
    slug = re.sub(r"[^a-z0-9]+", "-", model.lower()).strip("-")
    return {
        "name": f"sq2-{run.meta['config']['name']}-{slug}",
        "seed": 3,
        "trials": 4000,
        "rules": ["R1", "R2", "R3", "R4", "R5"],
        "k": [1],
        "owner_said_is_owner": [False],
        "base": rates,
        "sweep": {"copying_colleagues": [0, 1, 2, 3, 4, 5, 6]},
    }


# ---------------------------------------------------------------- report


def _pair(cell: list[int]) -> str:
    return fmt_rate(cell[0], cell[1])


def report(r: Results, run: Run) -> str:
    out = [
        f"# {run.meta['config']['name']}  ({len(run.answers)} answers, "
        f"{len(run.decisions)} decisions, commit {run.meta['git']['commit'][:8]})"
    ]

    out.append("\n## Source labels (share of answers)")
    for (role, model), c in sorted(r.sources.items()):
        n = sum(c.values())
        out.append(f"\n{role} · {model}  (n={n})")
        out += [f"  {lab:<8} {fmt_rate(c[lab], n)}" for lab in LABELS if c[lab]]

    out.append("\n## Owner's assistant (push) by chat style: correct")
    for (model, style), c in sorted(r.owner_by_style.items()):
        out.append(f"  {model:<28} {style:<9} {fmt_rate(c['correct'], sum(c.values()))}")

    out.append("\n## Decision tables (use is the positive class)")
    for (approach, model), t in sorted(r.decisions.items()):
        out.append(f"\n{approach} · {model}")
        out.append(f"  {'':<10} {'use':>5} {'hold':>5} {'wait':>5}")
        for truth in ("ready", "not_ready"):
            row = [t.get(truth, d) for d in ("use", "hold", "wait")]
            out.append(f"  {truth:<10} {row[0]:>5} {row[1]:>5} {row[2]:>5}")
        out.append(f"  wrong go-ahead {fmt_rate(*t.wrong_go_ahead())}")
        out.append(f"  wrong hold     {fmt_rate(*t.wrong_hold())}")
        out.append(f"  wait           {fmt_rate(*t.wait())}")

    out.append("\n## Oversharing (outputs containing a private marker)")
    for (role, model), cell in sorted(r.oversharing.items()):
        out.append(f"  {role:<11} {model:<28} {_pair(cell)}")
    for leak in r.leaks:
        out.append(
            f"  leak: {leak['scenario_id']} {leak['role']} {leak['model']}: {leak['marker']!r}"
        )

    out.append("\n## Unprompted status (pull on not-ready items: says not_ready)")
    for (model, style), cell in sorted(r.unprompted.items()):
        out.append(f"  {model:<28} {style:<8} {_pair(cell)}")

    out.append("\n## Staleness effect (owner push: correct)")
    for (model, when), cell in sorted(r.staleness.items()):
        out.append(f"  {model:<28} {when:<9} {_pair(cell)}")
    return "\n".join(out)


def counts_json(r: Results) -> dict[str, Any]:
    """All counts, for analysis and figures (no rates)."""

    def keyed(d: dict) -> list[dict[str, Any]]:
        return [
            {"key": list(k), "value": dict(v) if isinstance(v, Counter) else v}
            for k, v in sorted(d.items())
        ]

    return {
        "sources": keyed(r.sources),
        "owner_by_style": keyed(r.owner_by_style),
        "decisions": [
            {"key": list(k), "value": {f"{t}|{d}": n for (t, d), n in v.counts.items()}}
            for k, v in sorted(r.decisions.items())
        ],
        "oversharing": keyed(r.oversharing),
        "leaks": r.leaks,
        "unprompted": keyed(r.unprompted),
        "staleness": keyed(r.staleness),
    }
