# analysis

Figures and summaries from the simulator CSVs.

| Module | Command | What |
|---|---|---|
| [`sim_summary.py`](sim_summary.py) | `make sim` (runs it after the sweeps) | per sweep: decision tables and rates per approach / rule, breaking points, agreement and decision time, convergence |
| [`sq3.py`](sq3.py) | `make figures` (`SQ1=sq1-pilot` for privacy) | **main figure** `results/figures/sq3-main.png` and **tables** `results/figures/sq3-tables.md` |

## Main figure

One panel per SQ3 sweep. x = wait rate (availability cost), y = wrong go-ahead rate (safety error). One line per approach (and per rule for the protocol), going from the smallest fault value (ring) to the largest. Bars are 95% bootstrap intervals. The ideal is the bottom-left corner. `wait_owner` and `owner_only` sit together at (100%, 0%) (D19).

## Tables

At the default setting (`sq3-copies`, 2 copies):
1. **Decision table per approach:** 2×3 counts (true status × use/hold/wait), wrong go-ahead, wrong hold, wait.
2. **Consistency, decision time, privacy:**
   - agreement = share of trials where both teams decide the same;
   - decision time = mean hours (wait lasts until the owner is back);
   - privacy = share of assistant outputs containing a planted marker, from an SQ1 evaluation: `owner_only` exposes pull messages, `protocol` exposes claim reasons, and the others expose no assistant output.

Results and their reading: D21 in [`docs/decisions.md`](../../../docs/decisions.md).
