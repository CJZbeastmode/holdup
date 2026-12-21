# holdup

A peer-to-peer "work status" layer for AI coding assistants, and a test lab that measures when it works.

When a developer tells only their own assistant that work is unfinished ("don't enable the flag yet") and then goes offline, other people's assistants still learn that status and decide `use`, `hold` or `wait`, with no central coordinator.

TUM Master Practical Course: Decentralized Information Systems, group project.

## How it works

```
 owner's assistant ──claim──▶ owner's node ◀──gossip──▶ other nodes ◀── colleagues' assistants
  (reads the chat)            (claim log)    (anti-entropy)  (claim logs)     (read code, tests, ticket)
                                                                 │
                                         asking assistant ──▶ rule R1–R5 ──▶ use / hold / wait
```

- **Claims.** An assistant turns what it knows into a short claim: `ready`, `not_ready` or `unknown`, plus a reason type and the evidence behind it. Claims never carry chat text. The node fills in the rest: id, version, vector clock, expiry.
- **Nodes.** Every person's assistant runs a node with an append-only claim log. Nodes sync with random peers (anti-entropy), so a claim keeps spreading after its owner goes offline.
- **Rules.** The asking node combines what its log holds:
  - R1: simple majority;
  - R2: any not_ready blocks;
  - R3: newest claim per source;
  - R4: copies of the same evidence count once;
  - R5: R4, and a ready from the owner's side is required.
- **Baselines.** Visible signals only, a central status board, waiting for the owner, and asking only the owner's assistant. All run on the same scenarios and faults.

Exact definitions: [`docs/glossary.md`](docs/glossary.md) and [`docs/decisions.md`](docs/decisions.md) (D10, D11, D17).

## Research questions

- **SQ1. How do the sources fail?** How often each source (code, tests, ticket, a colleague's assistant, the owner's assistant) is stale, silent, wrong or a copy, and whether the owner's assistant shares only the status, not the chat.
- **SQ2. Which protocol spreads and combines claims without a coordinator?** Safety (once the owner's newest `not_ready` has arrived, never `use`), convergence, and how many faulty or copied claims each rule tolerates.
- **SQ3. Central board or decentralized protocol?** Safety, availability, consistency and privacy as faults grow.

## Status

| Part | State |
|---|---|
| Decision rules R1–R5, with the safety property tested on random claim sets | ✅ |
| Simulator: all five approaches, teams, convergence time, fault sweeps | ✅ |
| Scenario builder, scripted and LLM assistants (OpenRouter), SQ1 runner, evaluator | ✅ code. **Pilot with real models: not run yet** |
| Real nodes in Docker: HTTP API, gossip, discovery, board mode, fault switches | ✅ `make demo` runs in CI on every PR |
| Safety and convergence arguments | ✅ [`docs/arguments.md`](docs/arguments.md) |
| SQ3 main figure and tables | ✅ code (D21). Final numbers need the SQ1 rates |
| Scenarios | 5 of the planned 20–30 |
| Paper, final demo | not started |

**First results** use **made-up fault rates** until the SQ1 pilot measures them:
- **Copies break only the simple majority (R1).** With a correct owner, R2–R5 never go ahead wrongly, even with 6 copies (D13).
- **Without a current claim from the owner, R2–R4 go ahead wrongly in about 30% of not-ready cases.** R5 is only as wrong as the owner's assistant (about 4%), and waits about 30% of the time (D13, D21).
- **The board makes no wrong go-aheads, but its wait rate grows with how often owners forget to update it:** 11% → 83%. It waits more than R5 once owners forget more than about 20% of the time (D21).
- **Claims reach every online node in a few gossip rounds.** The main risk is a handoff claim that is lost in the owner's last online round (D18).

## Quick start

Needs [uv](https://docs.astral.sh/uv/) and Docker. Go 1.23+ is optional: without it, `make` runs Go in the `golang:1.23` image.

```sh
cp .env.example .env     # OpenRouter and/or DeepSeek key for LLM runs; never commit .env
make check               # Go fmt/vet/test + Python lint/tests + schema validation
make demo                # spec §4.10 on real nodes in Docker: the owner goes offline, the asker holds
```

To try the node API by hand:

```sh
make up                  # alice, bob, carol on :8081–8083, the board on :8084
curl -X POST localhost:8081/claims -d '{"item":"flag:new_refund_flow","version":"c77e01d",
  "status":"not_ready","reason_type":"in_progress","based_on":"owner_chat","trigger":"status_change"}'
curl -X POST localhost:8081/admin/faults -d '{"offline":true}'          # alice goes offline
curl -X POST localhost:8082/decide -d '{"item":"flag:new_refund_flow","version":"c77e01d","rule":"R4"}'
make down
```

## Running with real LLMs

Tests and `make demo` never call a model. Only `make sq1`, and the live runner with a `model` set, do. There are two routes; **the model id in the config decides which one a call takes** (D23):

| | DeepSeek's own API | OpenRouter |
|---|---|---|
| Model ids | `deepseek-api/<id>`, e.g. `deepseek-api/deepseek-flash`, `deepseek-api/deepseek-v4-pro` | anything else, e.g. `nvidia/nemotron-3.5-super-vl:free` |
| Key in `.env` | `DEEPSEEK_API_KEY` | `OPENROUTER_API_KEY` |
| Cost | paid, billed to the group's DeepSeek account (a pilot costs cents) | free with `:free` ids (D22) |
| Config setting | needs `"allow_paid": true` | nothing extra |
| Config file | `experiments/sq1-pilot.json` (default) | `experiments/sq1-pilot-openrouter.json` |

**Setup:** `cp .env.example .env` and fill in the key for the route you use. Ask Jay for the keys; they are shared privately, never committed.

**Switch by picking the config:**

```sh
make sq1 && make eval                                                    # DeepSeek (default)
make sq1 SQ1=sq1-pilot-openrouter && make eval RUN=sq1-pilot-openrouter  # free models (Nemotron, Gemma) via OpenRouter
```

To change models, edit `models` in the config, or copy it to a new `experiments/sq1-<name>.json`. Each config writes to its own `results/<name>/`, so runs on different routes never mix. A config can mix both kinds of ids.

**Good to know:**
- **Free-only by default.** A paid OpenRouter id, or any `deepseek-api/` id, is refused unless the config sets `"allow_paid": true` (D22). The runner checks every model before the first call.
- **Free models can be busy.** Free OpenRouter models share an upstream quota and sometimes answer 429/503. Retries help with short bursts. If a run stops, rerun it: answers are cached in `results/llm-cache/`, so it continues where it stopped and finished calls cost nothing.
- **Google models on OpenRouter** use the group's Google AI Studio key, stored in OpenRouter's BYOK settings, not in `.env`.
- **DeepSeek names models by alias** and can update the model behind one. Every call records the model id that answered (`calls.jsonl`); do final runs in one short window. DeepSeek doesn't report cost per call, so `cost_usd` is `null` there.
- Details: [`py/privstatus/runner/README.md`](py/privstatus/runner/README.md), D14, D22, D23 in [`docs/decisions.md`](docs/decisions.md).

## Commands

| Command | Does |
|---|---|
| `make check` | all tests and linters; run before every PR |
| `make fmt` | format Go and Python |
| `make demo` | live run on real nodes, all five approaches, with expected decisions |
| `make up` / `make down` | a small node network to try by hand |
| `make sim [EXP=name]` | simulator sweeps (`experiments/sq2-*`, `sq3-*`) → `results/*.csv` + summary |
| `make figures` | SQ3 main figure and tables → `results/figures/` |
| `make scenarios` | build `scenarios/*.yaml` into repos, tickets and chats → `build/` |
| `make sq1 [SQ1=name] [SCRIPTED=1]` | SQ1 run: every source on every scenario (LLM, or scripted without a key). `sq1-pilot` uses DeepSeek's API, `sq1-pilot-openrouter` free Nemotron and Gemma on OpenRouter |
| `make eval [RUN=name] [EXPORT=1]` | evaluate an SQ1 or live run; `EXPORT=1` writes simulator configs with the measured rates |

## Reproduce the results

Every number and figure comes from a config in [`experiments/`](experiments/) with a fixed seed, so the same commit gives the same results. Output goes to `results/` (git-ignored). Results and how to read them are in [`docs/decisions.md`](docs/decisions.md); the entry for each result is linked below.

Needs: `uv`, Docker (Go runs in the `golang:1.23` image if it isn't installed), and for SQ1 an `OPENROUTER_API_KEY` in `.env`.

| Result | Command | Output | Decision |
|---|---|---|---|
| Safety property (R2–R5 never `use` after the owner's newest `not_ready`) | `make check` | `TestSafetyProperty` in `go/internal/rules` | D11, [`docs/arguments.md`](docs/arguments.md) |
| SQ2: copied claims and claim lifetime | `make sim EXP="sq2-copies sq2-ttl"` | `results/sq2-*.csv` + printed summary | D12, D13 |
| SQ2: convergence time | `make sim EXP=sq2-convergence` | printed convergence table | D18 |
| **SQ3: main figure and tables** | `make sim EXP="sq3-copies sq3-board-forget sq3-absence sq3-owner-wrong sq3-loss"` then `make figures` | `results/figures/sq3-main.png`, `sq3-tables.md` | D19–D21 |
| SQ3: message loss with an early ask (exploratory) | `make sim EXP=sq3-loss-early` | printed summary | D21 |
| Live run on real nodes (spec §4.10, all five approaches) | `make demo`, then `make eval RUN=live-demo` | `results/live-demo/` | D17, D21 |
| SQ1 pipeline without an LLM | `make sq1 SCRIPTED=1` then `make eval` | `results/sq1-pilot/` | D16 |
| SQ1 pilot with real models (DeepSeek API) | `make sq1` and `make eval` (needs `DEEPSEEK_API_KEY`) | `results/sq1-pilot/` (answers, claims, decisions, calls with exact model ids) | D16, D23 |
| SQ1 pilot with real models (OpenRouter, free models) | `make sq1 SQ1=sq1-pilot-openrouter` and `make eval RUN=sq1-pilot-openrouter` (needs `OPENROUTER_API_KEY`) | `results/sq1-pilot-openrouter/` | D14, D16, D22 |
| Simulator with measured SQ1 rates | `make eval EXPORT=1`, then `make sim EXP=sq2-sq1-pilot-<model>` | `experiments/sq2-sq1-pilot-<model>.json`, results as above | D18 |

`make sim` with no `EXP` runs every `sq2-*` and `sq3-*` config; each one takes a few seconds. `make figures` fills the privacy column from `results/sq1-pilot` once that run has been evaluated (`SQ1=<run>` for another run); until then the column says so.

**What makes a run reproducible**
- **Simulator:** each trial has its own random stream from `(seed, point, trial)`, so adding points or trials doesn't change the others.
- **Scenarios:** builds are byte-for-byte reproducible for a given seed, including the git commit hashes.
- **LLM runs:** answers are cached by their exact request in `results/llm-cache/`, so rerunning a config costs nothing. Every run writes `run.json` with the config, git commit (and whether the tree had uncommitted changes), builder version and prompt hashes.
- **Rates:** all rates are computed from raw records afterwards, with true-status denominators and 95% bootstrap intervals (D6).

The SQ2 and SQ3 numbers in D13 and D21 use **made-up fault rates** (D12) until the SQ1 pilot measures them. To redo them with measured rates, use the last row of the table.

## Layout

```
go/
  cmd/node/        status node; --board runs the central board
  cmd/sim/         simulator
  internal/        claim, claimlog, clock, gossip, rules, discovery, faults, node, sim
py/privstatus/
  scenarios/       builder: repo, ticket, owner's chat, hidden truth
  assistants/      owner's, colleague's and asking assistants (scripted and LLM); prompts/
  runner/          SQ1 runner and live runner
  eval/            labels, metrics, oversharing, simulator export
  analysis/        simulator summaries, SQ3 figure and tables
scenarios/         scenario YAML files (validated against docs/schemas/)
experiments/       one config per experiment: sq2-*/sq3-* simulator, sq1-* SQ1 runner, live-* live runner
deploy/            node Dockerfile and a small compose file
docs/              see below
```

The main packages have a README that explains them (`claimlog`, `clock`, `gossip`, `node`, `rules`, `sim`, and every Python package). The small ones (`claim`, `discovery`, `faults`) are explained in their package doc comments and in the node README.

## Docs

- [`docs/build-order.md`](docs/build-order.md): phases and task checklists
- [`docs/decisions.md`](docs/decisions.md): dated decisions log (D1–D21), results, and open questions
- [`docs/glossary.md`](docs/glossary.md): the words we use, and their code names
- [`docs/arguments.md`](docs/arguments.md): safety and convergence arguments
- [`docs/schemas/`](docs/schemas/): claim, decision and scenario formats (JSON Schema), with examples
- [`docs/api/openapi.yaml`](docs/api/openapi.yaml): node HTTP API (draft)
- [`spec.html`](spec.html): early project draft (background; `docs/` wins where they differ)
- [`AGENTS.md`](AGENTS.md): rules for AI coding tools, and a good repo overview for humans
