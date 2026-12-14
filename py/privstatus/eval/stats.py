"""Shared statistics: the 2×3 decision table and bootstrap intervals (D6, glossary Metrics).

Used by the simulator summary (analysis/sim_summary.py) and the SQ1 evaluator.
"""

import random
from collections import defaultdict
from dataclasses import dataclass, field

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
