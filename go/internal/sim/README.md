# sim

The simulator: one work item, its owner, colleagues and an asking node, gossiping claims on a **fake clock**, with sources that fail at set rates. For each trial it records what every decision rule decides. Thousands of trials per setting give the SQ2 numbers.

It reuses the real `claim`, `claimlog`, `gossip` and `rules` packages, so the simulator tests the same code the node runs.

## Running

```sh
make sim                  # every experiments/*.json, then the summary
make sim EXP=sq2-copies   # one experiment
```

This writes raw rows to `results/<name>.csv` (git-ignored) and prints a summary from [`sim_summary.py`](../../../py/privstatus/analysis/sim_summary.py): decision tables, rates with bootstrap intervals, and breaking points. To look at a subset:

```sh
cd py && uv run python -m privstatus.analysis.sim_summary ../results/sq2-copies.csv --where owner_fault=correct
```

## One trial

Time is in simulated hours from the moment the item is merged (t = 0).

1. **Truth:** the item is ready with `p_ready`, else not ready.
2. **Owner's assistant** draws one way of reading the chat:

   | Fault | Probability | Claims |
   |---|---|---|
   | silent | `p_owner_silent` | none at all (every trigger missed) |
   | unknown | `p_owner_unknown` | `unknown` |
   | wrong | `p_owner_wrong` | the opposite of the truth |
   | stale | `p_owner_stale` | about v1, while the code is now v2 (the `new_commit` trigger was missed); status is a coin flip. A claim stamped v2 but repeating an old chat is a **wrong** claim (D18) |
   | correct | the rest | the truth |

   The owner claims at t = 0 (`item_visible`) and renews at 90% of the lifetime while online (`before_expiry`). With `p_handoff` it writes a handoff just before going offline (`going_offline`). At `owner_online_hours` the owner's node goes offline (D9).
3. **Copying colleagues** (`copying_colleagues`) each publish a `based_on: code` claim at a random time before the ask. It says ready, unless the item is not ready and `p_visible_ready` fails.
4. **Told teammates** (`told_teammates`) publish the truth as `owner_said` at a random time while the owner is online.
5. **Extra nodes** (`extra_nodes`) only relay.
6. **Every hour:** claims due that hour are made, then each online node does one anti-entropy round (`gossip.Round`) with one random online peer. With `p_drop` the whole sync is dropped. Only whole syncs are dropped, so logs never have gaps (see the claimlog README).
7. **At `ask_at_hours`** every asking node (`askers`, one per team) decides with every approach in the config (below).

All claims last `claim_ttl_hours`.

## Approaches (SQ3, D19)

`"approaches"` in the config (default: only `protocol`):

| Approach | Decision |
|---|---|
| `visible_only` | visible signals say ready → use, else hold |
| `board` | the owner writes the true status by hand at merge time, or forgets (`p_board_forget`). Board down (`p_board_down`), no entry, or an entry about another version → wait; else the entry decides |
| `wait_owner` | always wait |
| `owner_only` | pull to the owner's node: offline while the owner is away (D9), so wait |
| `protocol` | each rule run on the asker's own log |

**Decision time** (`decision_time_h`): 0 for use or hold; a wait lasts until `owner_back_hours`. With `askers >= 2`, teams decide on their own logs, so the summary can report **agreement**.

Board faults are drawn after the gossip loop and extra askers are added last, so a config without SQ3 settings gives exactly the same trials as before.

## Configs

`experiments/<name>.json`:

```json
{
  "name": "sq2-ttl",
  "seed": 2,
  "trials": 4000,
  "rules": ["R1", "R2", "R3", "R4", "R5"],
  "k": [1],
  "owner_said_is_owner": [false],
  "base": {"copying_colleagues": 2},
  "sweep": {"claim_ttl_hours": [12, 24, 48, 72, 168], "p_handoff": [0, 0.7]}
}
```

- `base` overrides `DefaultSetting()` in [`setting.go`](setting.go).
- `sweep` lists values per setting. Every combination is a **point**; every point runs `trials` trials.
- Unknown field names and invalid probabilities are rejected when the config loads.

Each trial gets its own random stream from `(seed, point, trial)`, so any single trial can be replayed. Adding points or trials doesn't change the others.

## Output

One CSV row per trial × asker × approach (× rule × K × owner's-side setting for the protocol). Raw records only; all metrics are computed afterwards (D6):

| Column | Meaning |
|---|---|
| `experiment`, `point`, `trial`, `seed` | which run |
| `approach`, `asker` | which approach, which team's asking node (0, 1, …) |
| `rule`, `k`, `owner_said_is_owner` | which rule run (protocol only; empty otherwise) |
| `true_status`, `decision` | the two axes of the decision table |
| `decision_time_h` | 0 for use/hold; hours until the owner is back for wait |
| `n_used` | claims behind the decision |
| `owner_fault`, `owner_claims` | what the owner's assistant did |
| `owner_claim_arrived_h` | when the asker first held the owner's newest claim (empty if never) |
| `owner_claim_converged_h` | convergence time: rounds (hours) from the owner's last claim until every node online at that hour held it (empty if never) |
| every setting field | so results can be grouped by any setting |

## Convergence

`make sim EXP=sq2-convergence` sweeps the number of nodes and the drop rate, and the summary prints the convergence time per setting (median, 90th percentile, max, share never). Within one hour nodes sync one after another, so a claim can travel several hops in one "round". The numbers are a lower bound on rounds. See `docs/arguments.md`.

## First results

See D13 in [`docs/decisions.md`](../../../docs/decisions.md). In short:
- copies only break R1;
- R2–R4 fail when the owner's claim isn't current at ask time;
- R5's wrong go-ahead rate equals the owner's assistant's error rate;
- the claim lifetime must cover the absence.

## Limits (v0)

- One work item per trial; each asker decides once.
- Fault rates are made up until SQ1 measures them.
- Owner faults are drawn once per trial, so all the owner's claims share the same mistake.
- Colleagues all read the same visible signals.
- No stale relays (`based_on: claim`) yet.
- Gossip is one random peer per node per hour.
