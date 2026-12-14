# holdup

A peer-to-peer "work status" layer for AI coding assistants, and a test lab that measures when it works.

When a developer tells only their own assistant that work is unfinished ("don't enable the flag yet") and then goes offline, other people's assistants still learn that status and decide `use`, `hold` or `wait`, with no central coordinator.

TUM Master Practical Course: Decentralized Information Systems, group project.

## Docs

- [`docs/build-order.md`](docs/build-order.md): phases and task checklists
- [`docs/glossary.md`](docs/glossary.md): the words we use, and their code names
- [`docs/decisions.md`](docs/decisions.md): dated decisions log and open questions
- [`docs/schemas/`](docs/schemas/): claim, decision and scenario formats (JSON Schema), with examples
- [`docs/api/openapi.yaml`](docs/api/openapi.yaml): node HTTP API (draft)
- [`docs/arguments.md`](docs/arguments.md): safety and convergence arguments
- [`spec.html`](spec.html): early project draft (background; `docs/` wins where they differ)
- [`AGENTS.md`](AGENTS.md): rules for AI coding tools (and a good repo overview for humans)

## Setup

Needs [uv](https://docs.astral.sh/uv/) and either Go 1.23+ or Docker (`make` runs Go checks in the `golang` image if Go isn't installed).

```sh
cp .env.example .env     # add API keys later; never commit .env
make check               # Go fmt/vet/test + Python lint/tests + schema validation
```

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
| SQ1 pilot with real models | fill in `models` in `experiments/sq1-pilot.json`, then `make sq1` and `make eval` | `results/sq1-pilot/` (answers, claims, decisions, calls with exact model ids) | D14, D16 |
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
go/          node, board and simulator (Go)
py/          scenario builder, assistants, runners, evaluator, analysis (Python, package privstatus)
scenarios/   scenario YAML files, validated against docs/schemas/scenario.schema.json
experiments/ one config per experiment: sq2-*/sq3-* simulator, sq1-* SQ1 runner, live-* live runner
deploy/      node Dockerfile and a small compose file (make up / make down)
docs/        see above
```
