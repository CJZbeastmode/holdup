# runner

## SQ1 runner (`sq1.py`)

Asks every source about every scenario and records the raw answers. No Go nodes: claims are made in-process. The phase 2 runner adds real nodes.

```sh
make sq1 SCRIPTED=1          # scripted assistants: no LLM, no key, checks the pipeline
make sq1                     # experiments/sq1-pilot.json with real models (OPENROUTER_API_KEY in .env)
make sq1 SQ1=sq1-something   # another config
```

### Config

`experiments/sq1-<name>.json`:

```json
{
  "name": "sq1-pilot",
  "models": ["<openrouter model id>", "<another>"],
  "scenarios": [],
  "triggers": ["status_change", "going_offline"],
  "repeats": 3,
  "temperature": 0.7,
  "seed": 0,
  "claim_ttl_hours": 168,
  "providers": null
}
```

- `models`: OpenRouter model ids (D14). Empty means the run refuses to start (except `--scripted`).
- `scenarios`: empty = every file in `scenarios/`.
- `repeats`: samples per scenario and model. Each repeat is cached separately.
- `providers`: pin OpenRouter hosts for final runs, so the same model is always served by the same host.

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
