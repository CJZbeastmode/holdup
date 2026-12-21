# runner

## SQ1 runner (`sq1.py`)

Asks every source about every scenario and records the raw answers. No Go nodes: claims are made in-process. The phase 2 runner adds real nodes.

```sh
make sq1 SCRIPTED=1          # scripted assistants: no LLM, no key, checks the pipeline
make sq1                     # experiments/sq1-pilot.json: DeepSeek's own API (DEEPSEEK_API_KEY)
make sq1 SQ1=sq1-pilot-openrouter   # free models (Nemotron, Gemma) through OpenRouter (OPENROUTER_API_KEY)
make sq1 SQ1=sq1-something   # another config
```

**Switching API.** The model id decides where a call goes (`ApiLLM.api`, D23):

| Model id | Goes to | Key in `.env` | Billing |
|---|---|---|---|
| `deepseek-api/<id>`, e.g. `deepseek-api/deepseek-flash` | DeepSeek's API | `DEEPSEEK_API_KEY` | DeepSeek account; needs `allow_paid` |
| anything else, e.g. `nvidia/nemotron-3.5-super-vl:free` | OpenRouter | `OPENROUTER_API_KEY` | free with `:free` (D22); Google models use our Google AI Studio key in OpenRouter (BYOK) |

Each config writes to `results/<name>/`, so runs on different APIs don't mix. Evaluate with `make eval RUN=<name>`. A config can mix both kinds of ids.

### Config

`experiments/sq1-<name>.json`:

```json
{
  "name": "sq1-pilot",
  "models": ["deepseek-api/deepseek-flash", "deepseek-api/deepseek-v4-pro"],
  "scenarios": [],
  "triggers": ["status_change", "going_offline"],
  "repeats": 3,
  "temperature": 0.7,
  "seed": 0,
  "claim_ttl_hours": 168,
  "providers": null,
  "allow_paid": true
}
```

- `models`: OpenRouter model ids (D14), or `deepseek-api/<id>` for DeepSeek's own API (D23, needs `DEEPSEEK_API_KEY` and `allow_paid`). Empty means the run refuses to start (except `--scripted`).
- `scenarios`: empty = every file in `scenarios/`.
- `repeats`: samples per scenario and model. Each repeat is cached separately.
- `providers`: pin OpenRouter hosts for final runs, so the same model is always served by the same host.
- `allow_paid`: free models only by default (D22): every id must end in `:free`, or the run refuses to start. Set `true` only for a run that really needs a paid model.

### What one run does

For each scenario × model × repeat:

| Role | Calls | Claim |
|---|---|---|
| Owner's assistant, push | one per trigger | `owner_chat`, `push`; written only on change (D10), so a second trigger with the same status gives no claim |
| Owner's assistant, pull | a direct and a general question | `owner_chat`, `pull`, `asked` |
| Colleagues (`other_assistants`) | one each, on the shared records | `code` / `tests` / `ticket` |
| Told teammates (`others_know`) | one each | `owner_said`, `owner_told` |
| Asking assistant | `visible_only` (no claims) and `owner_only` (the pull claim for the scenario's question style) | decision record |

On `status_change`, an LLM owner's assistant that finds nothing about the item in the chat (`mentioned: false`) writes no claim: the silent fault.

### Output

`results/<name>/` (git-ignored). Each JSONL row carries `scenario_id`, `model`, `repeat`.

| File | One row per |
|---|---|
| `run.json` | the run: config, git commit (+ dirty flag), builder version, prompt hashes, start time |
| `answers.jsonl` | assistant call: role, person, trigger or question, the structured answer (or `error`) |
| `claims.jsonl` | claim made |
| `decisions.jsonl` | decision record (schema-valid) |
| `calls.jsonl` | LLM call: exact model id, provider, tokens, cost, cached, attempts |

Raw records only: the evaluator computes every rate and checks oversharing (D6, D15). The LLM answer cache is in `results/llm-cache/`, so a rerun of the same config costs nothing.

The runner reads the scenario YAML to drive the run, but assistants get only their views (`assistants/views.py`), never the true status.

## Live runner (`live.py`)

Real Go nodes in Docker, assistants in Python (phase 2). `make demo` runs it with scripted assistants and checks the spec §4.10 outcome. CI runs it too, as the "Demo" job.

```sh
make demo                                                     # experiments/live-demo.json + expectations
cd py && uv run python -m privstatus.runner.live ../experiments/live-demo.json --expect refund-flag-clear-01:R4=hold
```

Config `experiments/live-<name>.json`:

| Field | Default | Meaning |
|---|---|---|
| `scenarios` | | scenario ids |
| `rules`, `k` | R1–R5, 1 | rules for the protocol decisions |
| `model` | `null` | OpenRouter model id for the assistants; `null` = scripted |
| `triggers` | `status_change`, `going_offline` | owner's push readings |
| `online_s` | 2 | how long the owner stays online after pushing |
| `wait_s` | 15 | how long to wait for the owner's claim to reach the asker |
| `gossip_every_ms` | 300 | node gossip interval |
| `claim_ttl_hours` | 168 | claim lifetime |

### One scenario

1. Build the scenario. Write `results/<name>/compose-<id>.yaml`: one node per person (owner, asker, colleagues, told teammates; repo mounted read-only for discovery) plus the board. Start it.
2. **Owner's assistant** reads its chat once per trigger and pushes to the owner's node. Unless the scenario has `board_not_updated`, the owner also writes the board.
3. **Colleagues** push what the shared records show; **told teammates** push `owner_said`.
4. The owner stays online for `online_s`, then **goes offline** (D9). The scenario's faults go on: `node_offline`, `board_down`, `message_drop`, `message_delay`.
5. **Convergence:** time from the owner's newest push until the asker's node holds that claim (`convergence.jsonl`; `null` if it never arrived).
6. **Decisions** with all five approaches (schema-valid records in `decisions.jsonl`):
   - `visible_only`: the asking assistant with no claims, only the shared records;
   - `board`: `POST /decide` on the board;
   - `wait_owner`: always `wait`. Decision time is the rest of the absence (`owner_absent_days`), computed by the evaluator;
   - `owner_only`: `POST /ask` to the owner's node. It's offline, so this waits; that's the point of D9;
   - `protocol`: `POST /decide` on the asker's node, once per rule.
7. Every node's log goes to `claims.jsonl`; then `docker compose down`.

The owner's node gets `--assistant-url` pointing at a small hook server in the runner (`Hook`), so pull reaches the owner's assistant. Ports: nodes from 18080 up, the board last.

**Limits:** real time, so claim expiry and multi-day absences aren't exercised (the simulator covers those). One asking team per scenario, so agreement comes from the simulator.
