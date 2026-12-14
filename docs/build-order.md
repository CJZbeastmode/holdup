# Build order

How we get from an empty repo to the paper. Based on [`spec.html`](../spec.html) §16, broken down into tasks.
Section numbers (§) refer to the spec. Tick boxes as you go; record any change to this plan in [`decisions.md`](decisions.md).

## Principles

- **Figures first.** Sketch the SQ1 table, the SQ2 example and the SQ3 figure as empty plots before building. Build only what fills them (§9).
- **Simulator before real nodes.** Rules + simulator give SQ2 results without any LLM or network. Real nodes are phase 2.
- **Small first.** Pilot every experiment on 2–3 scenarios and read the raw traces by hand before scaling.
- **Write expectations down first.** Before each experiment batch, note in `decisions.md` what we expect and how we will analyze it.
- **Contracts before code.** Glossary and the three formats (claim, decision, scenario) are agreed in phase 0; Go and Python both code against them.

## Overview

```
Phase 0  Foundations ──┬──> Phase 1a  Rules + simulator (Go)          ──┐
                       │                                                ├──> Phase 2  Node + runner ──> Phase 3  SQ3 ──> Phase 4  Paper
                       └──> Phase 1b  Builder + assistants + eval (Py) ─┘
                                  │                    ▲
                                  └── SQ1 fault rates ─┘ (feeds the simulator)
```

1a and 1b run in parallel. The only link between them: 1b's measured SQ1 fault rates replace 1a's made-up rates.

| Phase | Main output | Answers | Done when |
|---|---|---|---|
| 0 | Contracts, 5 scenarios, repo skeleton | — | Formats agreed, CI green on an empty skeleton |
| 1a | `internal/rules`, `cmd/sim` | SQ2 | Copied-claim example + first breaking points, no LLM |
| 1b | Builder, assistants, evaluator | SQ1 | Fault model measured, rates exported for the sim |
| 2 | Real node, runner, `make demo` | SQ2 | §4.10 runs end to end; safety + convergence arguments written |
| 3 | All 5 approaches compared | SQ3 | Main figure + tables done |
| 4 | Paper, tagged code, demo | all | Paper submitted; every figure reproducible from README |

---

## Phase 0 — Foundations

**Goal:** everyone codes against the same words and formats.

- [x] `docs/glossary.md` (needs group sign-off)
- [x] `docs/schemas/claim.schema.json` (draft v0.1, D8; needs group sign-off)
- [x] `docs/schemas/decision.schema.json` (draft v0.1, D8; needs group sign-off)
- [x] `docs/schemas/scenario.schema.json` (draft v0.1, D8; needs group sign-off)
- [x] `docs/api/openapi.yaml` for the node API (§8.4): draft v0.1 (D17), needs group sign-off
- [x] `docs/decisions.md` started (dated entries)
- [x] 5 scenario YAMLs in `scenarios/`, covering all three kinds (basic, spread, copying) and both ready and not-ready
- [ ] Empty plots sketched for SQ1 table, SQ2 example, SQ3 main figure
- [x] Repo skeleton: `go/` module, `py/` uv project, `Makefile` with `check`, `.gitignore` (incl. `.env`, `results/`), `.env.example`
- [x] CI (GitHub Actions): Go test + lint, Python test + lint, schema validation of `scenarios/*.yaml` (passes locally; first GitHub run pending)
- [ ] Reading list split between the four of us; notes go to `docs/reading/`

**Done when:** the group has signed off on glossary and schemas, and CI passes on the skeleton.

---

## Phase 1a — Rules + simulator (Go)

**Goal:** first SQ2 results without any LLM.

Core packages:
- [x] `internal/clock`: vector clock (tick, merge, compare → equal / before / after / concurrent)
- [x] `internal/claimlog`: in-memory append-only log (idempotent append, per-item lookup, `Seen` clock and `Missing` for gossip). Filtering of expired and out-of-date claims lives in `internal/rules` (D11)
- [x] `internal/rules`: R1–R5 as pure functions `Rule(Input) Result` (D11)
  - [x] R1 simple majority
  - [x] R2 not-ready blocks (`K` configurable)
  - [x] R3 newest per source only
  - [x] R4 copies count once (evidence groups via `based_on` / `derived_from`)
  - [x] R5 owner's side required (`owner_said` as owner's side is a parameter)
- [x] Unit tests: safety property for R2–R5 on random claim sets; worked examples for every rule
- [x] Hand-written test: code-based "ready" copies outvote the owner's "not ready" under R1; R2–R5 hold (`rules_test.go`, mirrors scenario 05)
- [x] `claim.Claim` Go type, round-trip tested against the schema example

Simulator (`cmd/sim`):
- [x] Fake clock (hourly steps) and fake network (whole-sync drops; owner offline per D9). Message delay and partitions between online nodes: not yet
- [x] In-process gossip between N simulated nodes, with the real `internal/gossip` code
- [x] Source models that fail at configurable rates: owner silent / unknown / wrong / stale; colleagues copying visible signals
- [x] Sweep config in `experiments/` → CSV in `results/`; fixed seeds, one random stream per trial
- [x] `make sim` (runs all experiments, then `py/privstatus/analysis/sim_summary.py`)
- [x] Expectations written first (D12), results recorded (D13)

**Done when:** we can show (a) the R1-fails example and (b) breaking points per rule against number of copied / faulty sources, with made-up rates. ✅ (D13)

---

## Phase 1b — Builder + assistants + evaluator (Python)

**Goal:** SQ1 fault model measured on real LLMs.

Scenario builder (`py/privstatus/scenarios`):
- [x] Pydantic models for scenario, claim, decision (mirroring `docs/schemas/`)
- [x] Build a git repo per scenario: flag, half-done feature, passing visible tests, commit messages
- [x] Ticket file and owner chat log in the requested style (clear / hinted / buried / outdated); templates for now (D15)
- [x] Plant private markers in the chat
- [x] Hidden acceptance tests stored apart from what assistants can see (generated from `true_status`, D15)

Assistants (`py/privstatus/assistants`), structured JSON output via OpenRouter (D14):
- [x] SQ1 runner (`py/privstatus/runner/sq1.py`, `make sq1`): raw answers, claims, decisions and calls per run
- [ ] Pilot run (D16) with real models, read by hand
- [x] Owner's assistant: chat log → claim (push and pull); only owned items; triggers from D10 (status change, item visible, new commit, going offline, before expiry); write only on change
- [x] Colleague's assistant: repo + ticket → claim (`based_on: code | tests | ticket`); `owner_told` trigger → claim with `based_on: owner_said`
- [x] Claim lifetime (`claim_ttl`) as an experiment setting (`claim_ttl_hours` in SQ1 configs)
- [x] Asking assistant: task + claims → `use | hold | wait`
- [x] Scripted (non-LLM) versions of all three, for CI and tests (`assistants/scripted.py`)
- [x] Model + version recorded with every call (`calls.jsonl`: exact model id, provider, tokens, cost; D14)

Evaluator (`py/privstatus/eval`):
- [x] Decision records stored raw; all counts and rates computed by the evaluator (see glossary, Metrics)
- [x] Decision table (2×3 counts: true status × `use`/`hold`/`wait`) per approach, rule and fault setting
- [x] Rates with true-status denominators, each reported with count, denominator and CI
- [x] Classify each source's wrong answers: stale, silent, wrong, copied (`eval/labels.py`)
- [x] Oversharing check: planted markers found in any output
- [x] Unprompted-status rate (general vs direct question) and staleness effect
- [x] Bootstrap 95% CIs (shared with the simulator summary: `eval/stats.py`)
- [x] Export per-source fault rates in a format the simulator reads (`make eval EXPORT=1` → `experiments/sq2-<run>-<model>.json`)

Scenarios:
- [ ] Grow from 5 to 20–30, balanced across kinds and ready / not-ready (§6)

**Done when:** the SQ1 table is filled and the fault rates are loaded into the simulator, replacing the made-up ones.

---

## Phase 2 — Node + runner

**Goal:** the protocol runs as real networked nodes.

Node (`go/cmd/node`):
- [x] Claim log persisted to one append-only file; reload on start (`claimlog.Open`)
- [x] HTTP API from §8.4: `/owners`, `/ask`, `/claims` (GET, POST), `/sync`, `/decide`, `/admin/faults` (`internal/node`, D17)
- [x] `internal/discovery`: owner from `OWNERS`, repo history, and `owner_chat` claims (instead of announcements, D17)
- [x] `internal/gossip`: anti-entropy round with a peer (exchange clocks, send missing claims); simulator switched to this package (byte-identical results). Periodic loop over HTTP in `internal/node`
- [x] Out-of-date marking when new commits touch an item (asker's version in `/decide`; D11, D17)
- [x] Push and pull modes (`POST /claims`; `POST /ask` through the assistant hook)
- [x] `--board` mode: central status board baseline ("owner forgot" = runner doesn't write; "board down" = offline switch)
- [x] `internal/faults`: delay / drop / offline switches

Runner (`py/privstatus/runner`):
- [x] CLI: build scenario → start nodes (Docker Compose) → run assistants → record claims + decisions to `results/` (with scenario, model versions, git commit) (`runner/live.py`)
- [x] `deploy/docker-compose.yaml`, `make up` (and `make down`; runs generate their own compose file per scenario)
- [x] `make demo`: the §4.10 run (Alice pushes `not_ready`, goes offline, claim spreads, Bob's node decides **hold** under R4); also scenario 05, where R1 is fooled by copies
- [x] CI: one short end-to-end run with scripted assistants ("Demo" job: `make demo`)

Writing:
- [x] Safety argument (R2+ never `use` after owner's newest `not_ready` arrives): `docs/arguments.md`
- [x] Convergence argument (gossip reaches all online nodes once one online node holds the claim): `docs/arguments.md`
- [x] Measure convergence time in the simulator (`owner_claim_converged_h`, `sq2-convergence`; D18)

**Done when:** `make demo` passes from a clean checkout and both arguments are written. ✅

---

## Phase 3 — SQ3: central vs decentralized

**Goal:** the main result.

- [x] Runner supports all five approaches (§1, SQ3): visible signals only · central board · wait for owner · ask only the owner's assistant · protocol (R1–R5) (live runner and simulator)
- [x] Same scenarios and same faults for every approach (simulator: every trial decides with all five, D19; live runner: every scenario)
- [x] Sweeps in the simulator: number of stale / copied sources, board forgetting rate, owner absence, message loss (`experiments/sq3-*.json`; D19–D21)
- [ ] Spot-check runs with real LLMs on a subset
- [x] Metrics (§7): wrong go-ahead, wrong hold, wait rate, decision time, agreement, privacy leaks, breaking point (`sim_summary`, `analysis/sq3.py`, `eval`)
- [x] Main figure: safety vs availability per approach as faults grow (`make figures` → `results/figures/sq3-main.png`)
- [x] Decision table (counts) for every approach (`sq3-tables.md`)
- [x] Table: consistency, decision time, privacy (`sq3-tables.md`; privacy from an SQ1 run)
- [ ] Stretch: gossip vs Raft (`hashicorp/raft`)

**Done when:** main figure and tables are final and reproducible from `experiments/` configs. Code ✅ (D21); final numbers need the SQ1 rates.

---

## Phase 4 — Paper, code, demo

- [ ] Paper (outline §17) in Overleaf
- [x] README: how to reproduce every figure ("Reproduce the results")
- [ ] Code tagged; scenario dataset published with true statuses
- [ ] Final presentation and live demo (owner goes offline → claim spreads → other team holds)

---

## If we fall behind (§18)

Cut in this order:
1. Stretch goals (Raft, signatures, Raspberry Pi).
2. Real nodes: run SQ2 and SQ3 in the simulator only; keep `make demo` minimal.
3. LLM runs: fewer scenarios with real LLMs; simulator with SQ1 rates for the sweeps.

Never cut: the rules + their safety tests, the scenario set with true statuses, and the evaluator. Without them there is no result.
