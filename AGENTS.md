# AGENTS.md

Rules for any AI coding agent (Codex, Claude Code, Cursor, …) working in this repo.

## Context

University group project (TUM, Master Practical Course: Decentralized Information Systems, group of 4).
Independent of any employer: ignore employer-specific tools, skills, plugins, workspaces and data, and never mix them into this repo.

**What we build:** a peer-to-peer "work status" layer for AI coding assistants. When an owner tells only their own assistant that work is unfinished ("don't enable the flag yet") and goes offline, other people's assistants still learn that status and decide `use`, `hold` or `wait`. Plus a test lab (scenarios, simulator, evaluator) that measures when it works.

**Source of truth:** the files in [`docs/`](docs/) (glossary, schemas, decisions, build order). [`spec.html`](spec.html) is an early draft: use it for background and intent, but where it disagrees with `docs/` or with what we have measured, `docs/` and the facts win. Don't treat spec details as requirements unless `docs/` adopts them. Record decisions in `docs/decisions.md`.

## Hard rules

- **Supervisor's position paper:** never ask for it, read it, or paste any part of it into a prompt, file or tool. It stays inside the group, off AI tools.
- **Secrets:** API keys live in a local `.env` only. Never commit `.env`, keys or raw LLM transcripts with keys in them.
- **Shared words:** use the glossary (`docs/glossary.md`, spec §12) exactly: owner, owner's assistant, asking assistant, node, work item, status, true status, claim, claim log, push/pull, claim trigger, anti-entropy, copied claim, oversharing, decision. Don't invent synonyms in code, data or docs.
- **Schemas are shared contracts:** changes to `docs/schemas/`, `docs/api/` or the glossary need agreement from the whole group. Don't change them as a side effect of another task; propose the change instead.
- **No chat text in claims:** a claim carries only status, reason type and a short reason. Any code path that could put owner-chat content into a claim, decision or log is a bug.
- **True status is hidden:** assistants must never see `true_status` or the hidden acceptance tests. Only the evaluator reads them.
- **Out of scope:** UI, cloud deployment, real company repos or chats, model training, merge-conflict handling. Stretch (only if asked): Raft, signatures, Raspberry Pi.
- Every line you write must be explainable by the human who commits it. Keep it small and readable over clever.

## Repo map (target layout, spec §13.1)

```
docs/          glossary.md · decisions.md · schemas/ (claim, decision, scenario) · api/openapi.yaml · reading/
go/
  cmd/node/    node; --board runs it as the central status board (baseline)
  cmd/sim/     simulator: same core, one process, fake clock + network
  internal/
    claimlog/  append-only log (memory + one file), expiry, out-of-date marking
    clock/     vector clocks
    discovery/ ownership lookup (OWNERS file, repo history, owner_chat claims)
    gossip/    anti-entropy sync
    rules/     decision rules R1–R5 (pure functions)
    faults/    fault injection
py/privstatus/
  scenarios/   builder: repo, flag, tests, ticket, chat log, hidden tests, private markers
  assistants/  owner's, colleague's and asking assistants (LLM, structured JSON)
  runner/      CLI for end-to-end runs
  eval/        scoring, oversharing check, metrics
  analysis/    figures
scenarios/     scenario YAML files
experiments/   one config per experiment
deploy/        docker-compose.yaml
results/       run output (git-ignored)
```

Not everything exists yet. Create directories as the phase needs them, not upfront. Phases and task checklists: [`docs/build-order.md`](docs/build-order.md).

## Stack and commands

- **Go** 1.23+, standard library only (`net/http`, `log/slog`). No extra deps without a decision log entry.
- **Python** 3.12 with `uv`; `httpx`, Pydantic (record formats), `openai` (OpenRouter, D14), `matplotlib` (figures, D21), `pytest`, `ruff`.
- **LLMs:** all through OpenRouter with the `openai` SDK (D14); open-weight models by default. Always structured JSON output, validated with Pydantic. Record the exact model id and provider with every call.

```
make check     # Go gofmt/vet/test -race + Python ruff/pytest (incl. schema validation). Run before every PR.
make fmt       # format Go and Python
make up        # docker compose: 3 nodes + board on ports 8081-8084 (make down stops them)
make demo      # live run of spec §4.10 on real nodes in Docker (fails if the asker doesn't hold)
make sim       # simulator: every experiments/sq2-*.json and sq3-*.json → results/*.csv + summary (EXP=name for one)
make scenarios # build scenarios/*.yaml into build/<id>/ (repo, ticket, chat, hidden truth)
make sq1       # SQ1 run (SQ1=sq1-pilot; needs OPENROUTER_API_KEY; SCRIPTED=1 runs without an LLM)
make eval      # evaluate an SQ1 or live run (RUN=sq1-pilot; EXPORT=1 writes simulator configs)
make figures   # SQ3 main figure + tables (results/figures/) from the sq3-* sweeps
```

- `make` runs Go in the `golang:1.23` Docker image if Go isn't installed locally.
- golangci-lint runs in CI only (config: `go/.golangci.yml`).
- Schema validation lives in `py/tests/test_schemas.py`: every file in `scenarios/` and `docs/schemas/examples/` is checked, plus a list of invalid records that must be rejected. When you change a schema, update the examples and add a rejection case.
- Experiment configs by prefix: `sq2-*` and `sq3-*` simulator, `sq1-*` SQ1 runner, `live-*` live runner.
- Go module: `github.com/CJZbeastmode/holdup/go`. Python package: `privstatus` (in `py/`, managed by `uv`; commit `uv.lock`).

## Conventions

- **Rules (R1–R5)** are pure functions: claims in, `use | hold | wait` out. The safety property (with R2+, once the owner's newest `not_ready` has arrived, never `use`) must have unit tests.
- **Ordering:** newer code version wins; same version → vector clock; neither has seen the other → concurrent. Never use wall-clock time for ordering (only for expiry).
- **Claim log** is append-only: never edit or delete entries; newer claims supersede, expired ones are ignored.
- **Reproducibility:** fixed seeds in the simulator; every run writes claims, decisions, scenario, model versions and git commit to `results/`.
- **Metrics:** always report the wait rate next to error rates. Use 95% bootstrap confidence intervals.
- **CI-safe tests:** tests must not call real LLMs. Use scripted assistants.
- **Git:** branch + PR, one reviewer. Small PRs, one piece (spec §5) per PR where possible.
