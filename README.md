# holdup

A peer-to-peer "work status" layer for AI coding assistants, and a test lab that measures when it works.

When a developer tells only their own assistant that work is unfinished ("don't enable the flag yet") and then goes offline, other people's assistants still learn that status and decide `use`, `hold` or `wait`, with no central coordinator.

TUM Master Practical Course: Decentralized Information Systems, group project.

## Docs

- [`docs/build-order.md`](docs/build-order.md): phases and task checklists
- [`docs/glossary.md`](docs/glossary.md): the words we use, and their code names
- [`docs/decisions.md`](docs/decisions.md): dated decisions log and open questions
- [`docs/schemas/`](docs/schemas/): claim, decision and scenario formats (JSON Schema), with examples
- [`spec.html`](spec.html): early project draft (background; `docs/` wins where they differ)
- [`AGENTS.md`](AGENTS.md): rules for AI coding tools (and a good repo overview for humans)

## Setup

Needs [uv](https://docs.astral.sh/uv/) and either Go 1.23+ or Docker (`make` runs Go checks in the `golang` image if Go isn't installed).

```sh
cp .env.example .env     # add API keys later; never commit .env
make check               # Go fmt/vet/test + Python lint/tests + schema validation
```

## Layout

```
go/          node, board and simulator (Go)
py/          scenario builder, assistants, runner, evaluator (Python, package privstatus)
scenarios/   scenario YAML files, validated against docs/schemas/scenario.schema.json
docs/        see above
```
