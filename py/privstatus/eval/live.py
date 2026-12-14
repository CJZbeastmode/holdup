"""Evaluate a live run (results/live-*): decision tables per approach, decision
time and convergence time. Picked by `python -m privstatus.eval` when the run
folder has a convergence.jsonl.

Decision time: 0 for use or hold; a wait lasts the rest of the owner's
absence (owner_absent_days, D19).
"""

import json
from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from privstatus.eval.stats import Table, fmt_rate
from privstatus.paths import SCENARIOS_DIR
from privstatus.records import Scenario
from privstatus.scenarios.build import load_scenario

ORDER = ["visible_only", "board", "wait_owner", "owner_only", "R1", "R2", "R3", "R4", "R5"]


@dataclass
class LiveResults:
    tables: dict[str, Table] = field(default_factory=lambda: defaultdict(Table))
    hours: dict[str, list[float]] = field(default_factory=lambda: defaultdict(list))
    convergence: list[dict[str, Any]] = field(default_factory=list)


def _jsonl(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text().splitlines() if line]


def evaluate_live(path: Path, scenarios_dir: Path = SCENARIOS_DIR) -> LiveResults:
    r = LiveResults()
    scenarios: dict[str, Scenario] = {}
    for row in _jsonl(path / "decisions.jsonl"):
        d = row["decision"]
        s = scenarios.setdefault(
            d["scenario_id"], load_scenario(scenarios_dir / f"{d['scenario_id']}.yaml")
        )
        run = d.get("rule") or d["approach"]
        r.tables[run].add(s.true_status.status, d["decision"])
        r.hours[run].append(s.owner_absent_days * 24 if d["decision"] == "wait" else 0.0)
    r.convergence = _jsonl(path / "convergence.jsonl")
    return r


def report_live(r: LiveResults, path: Path) -> str:
    out = [
        f"# {path.name} (live run)",
        "",
        f"{'approach':<13} {'wrong go-ahead':<36} {'wrong hold':<36} {'wait':<36} time (h)",
    ]
    for run in [x for x in ORDER if x in r.tables]:
        t = r.tables[run]
        mean = sum(r.hours[run]) / len(r.hours[run])
        out.append(
            f"{run:<13} {fmt_rate(*t.wrong_go_ahead()):<36} {fmt_rate(*t.wrong_hold()):<36}"
            f" {fmt_rate(*t.wait()):<36} {mean:.1f}"
        )
    out += ["", "Convergence (owner's newest claim → asker's node):"]
    for c in r.convergence:
        arrived = "never" if c["arrived_s"] is None else f"{c['arrived_s']} s"
        out.append(f"  {c['scenario_id']}: {arrived}")
    return "\n".join(out)
