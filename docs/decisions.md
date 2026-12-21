# Decisions

A dated log of project decisions. Newest at the bottom. This becomes the method section of the paper, so write down **why**, not just what.

**How to add an entry**
- Copy the template, take the next number, and write it the day the decision is made.
- Decisions that touch the glossary, `docs/schemas/` or `docs/api/` need the whole group. List who agreed.
- Never edit or delete an old entry. To change one, write a new entry that says `Supersedes D<n>` and mark the old one `Superseded by D<m>`.
- Before each experiment batch, add an entry with what we expect and how we will analyze it, **before** looking at results.

```markdown
## D<n> — <short title>
- **Date:** YYYY-MM-DD
- **Status:** accepted | proposed | superseded by D<m>
- **Agreed by:** <names or "whole group">
- **Decision:** <what we do>
- **Why:** <reasons, alternatives considered>
- **Affects:** <files, code pieces, metrics>
```

---

## D1 — `docs/` is the source of truth, not the spec
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** The files in `docs/` (glossary, schemas, decisions, build order) are binding. `spec.html` is an early draft that we keep for background and intent. Where it disagrees with `docs/` or with measured facts, `docs/` and the facts win.
- **Why:** The spec was drafted quickly and contains details nobody has checked. We'd rather adopt parts of it on purpose than inherit them by accident.
- **Affects:** `AGENTS.md`, all of `docs/`.

## D2 — Minimal AI-tool setup in the repo
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** Shared rules for AI coding tools live in `AGENTS.md` only. `CLAUDE.md` just imports it and adds Claude-only notes. No `.mcp.json`, shared skills or tool-specific settings for now.
- **Why:** The team uses different tools (Codex, Claude Code, others), and `AGENTS.md` works with all of them. Four people on a one-semester project don't need more setup to maintain. We'll add skills only if the same task keeps repeating.
- **Affects:** `AGENTS.md`, `CLAUDE.md`.

## D3 — Say "assistant", not "agent"
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** Code, data and the paper say "assistant" (owner's assistant, asking assistant, colleague's assistant). "Agent" is fine in conversation and when citing work that uses it.
- **Why:** One word per concept avoids mismatched names across Go, Python and the paper.
- **Affects:** `docs/glossary.md`, all identifiers.

## D4 — `reason_type` is a closed list with `other`
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** `reason_type` ∈ {`in_progress`, `planned_change`, `being_removed`, `blocked`, `other`}. `other` covers anything that doesn't fit, and the free-text `reason` explains it. If `other` turns up often in LLM runs, we read those reasons and add a new value with a new entry here.
- **Why:** A closed list keeps analysis by type possible, and schema validation never fails on a reason we didn't foresee. Free text would make each LLM name the same reason differently. There is no safety risk: decision rules never read `reason_type`.
- **Affects:** claim schema, owner's assistant prompt, SQ1 analysis.

## D5 — True status is `ready` or `not_ready`, never `unknown`
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** Every scenario's `true_status` is either `ready` or `not_ready`. `unknown` is only a claim status, never ground truth.
- **Why:** Hidden acceptance tests either pass or don't, so the truth is binary. A binary truth keeps scoring well defined (see D6).
- **Affects:** scenario schema, evaluator.

## D6 — Metrics: raw records, decision table, true-status denominators
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:**
  1. Runs store raw decision records only: scenario, approach, rule, fault settings, seed, true status, decision, claims used, timestamps. The evaluator computes all counts and rates from these records afterwards. Never store a rate as a run's output.
  2. The basic result for every approach, rule and fault setting is a 2×3 **decision table** of counts: true status (`ready`, `not_ready`) × decision (`use`, `hold`, `wait`).
  3. Wrong go-ahead rate = wrong go-aheads ÷ `not_ready` cases. Wrong hold rate = wrong holds ÷ `ready` cases. Wait rate = waits ÷ all cases, also split per true status.
  4. Every rate is reported with count, denominator and a 95% bootstrap CI.
- **Why:** Raw records let us add or redefine metrics (e.g. precision, recall) without re-running anything. Dividing by all decisions would make the rates depend on the mix of ready and not-ready scenarios, so results could be steered by choosing the scenarios. `wait` is a third outcome, so standard binary FP/FN terms don't map cleanly; the table shows everything.
- **Affects:** decision schema, evaluator, all figures, `docs/glossary.md` (Metrics).

## D7 — Build order
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** Follow `docs/build-order.md`: phase 0 (contracts), then 1a (rules + simulator, Go) and 1b (builder + assistants + evaluator, Python) in parallel, then 2 (real nodes), 3 (SQ3), 4 (paper). The phase 1a simulator uses its own simple in-process gossip and switches to `internal/gossip` in phase 2. Every assistant has a scripted (non-LLM) version for tests and CI.
- **Why:** Rules and the simulator give SQ2 results with no LLM or network, so the risky parts are tested early. Real nodes are the most likely to slip and are the first thing we can cut to a simulator-only result.
- **Affects:** `docs/build-order.md`.

## D8 — Schemas v0.1 for claim, decision and scenario
- **Date:** 2026-12-09
- **Status:** proposed
- **Agreed by:** Jay (needs whole group)
- **Decision:** Adopt `docs/schemas/{claim,decision,scenario}.schema.json` (JSON Schema 2020-12) with examples in `docs/schemas/examples/`. CI validates the examples and every file in `scenarios/`. Choices beyond the spec draft:
  1. **Decision record has no true status.** It refines D6.1: the evaluator joins `true_status` from the scenario by `scenario_id`. A record written in the asking assistant's process can't leak or depend on the truth.
  2. **`approach` and `rule` are separate fields** (`approach: protocol`, `rule: R4`) instead of `protocol/R4`, so filtering and grouping are simple. `rule` is required for `protocol` and forbidden otherwise. `rule_params` holds e.g. `k`.
  3. **Claims get `made_at`** (wall clock, for convergence time only, never ordering) and an optional **`trigger`** (`status_change | item_visible | going_offline | before_expiry | asked`) so SQ1 can tell which trigger fired or was missed.
  4. **Decision records carry `seed`, `faults` and `assistant`** (`kind: llm | scripted | rule_only`; `llm` requires `provider` and exact `model`).
  5. **Conditional rules:** `reason_type` required iff status is `not_ready`; `derived_from` non-empty iff `based_on: claim`; `spread` scenarios need `others_know`; `copying` scenarios need at least 2 other assistants.
  6. **Fault types:** `copied_claim`, `stale_claim`, `wrong_claim`, `missed_trigger`, `board_not_updated`, `board_down`, `node_offline`, `message_drop`, `message_delay`. One shared definition, used by scenarios and decision records.
  7. **Work item kinds:** `flag | endpoint | config | api | table`.
- **Why:** These are the contracts Go and Python code against. Strict schemas (`additionalProperties: false`) catch mistakes early, e.g. chat text sneaking into a claim as an extra field.
- **Affects:** `docs/schemas/`, `docs/glossary.md`, all Go and Python record types.

## D9 — Absent owner means offline node; `flag_merged` renamed to `merged`
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:**
  1. While the owner is absent (`owner_absent_days` > 0), the owner's node is offline too. It cannot answer pulls, renew claims or gossip. Only claims it pushed before going offline, and copies held by other nodes, are available.
  2. `workspace.flag_merged` in the scenario schema is renamed to `workspace.merged`: the item is in the shared codebase, whatever its kind.
- **Why:** (1) Matches reality: the owner's assistant runs on the owner's machine, which is closed while they are away. It is also what makes the problem hard; if the owner's node stayed online, approach 4 (ask only the owner's assistant) would always work. Making it explicit avoids each of us modelling it differently. (2) Items can be tables, endpoints or configs, not just flags.
- **Affects:** scenario schema, simulator, runner, `owner_only` approach.

## D10 — Claim triggers
- **Date:** 2026-12-09
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** Assistants write claims only on these triggers (recorded in the claim's `trigger` field):

  Owner's assistant, only about items the owner owns:
  1. `status_change`: the owner says something in the chat that changes an owned item's status. The main trigger.
  2. `item_visible`: an owned item is first merged or published. The node asks the assistant for a status at once; if the chat gives nothing clear, it writes `unknown`, never a gap.
  3. `new_commit`: a new commit touches an owned item. The assistant re-checks the chat and claims for the new version.
  4. `going_offline`: end of session or out-of-office set. A handoff claim for every open item. Best effort.
  5. `before_expiry`: renew a claim if the status still holds, otherwise let it lapse. Only while the owner is online.
  6. `asked`: pull from another node (not a push trigger).

  Any other assistant:
  7. `owner_told`: the owner told this person directly about an owned item. Writes a claim with `based_on: owner_said` (new value).

  Rules for all triggers: write only if the status differs from the assistant's own latest current claim on that item (renewals excepted). Claim lifetime `claim_ttl` is an experiment setting.
- **Why:**
  - `going_offline` is the trigger that matters most, but sessions often end abruptly (laptop closed), so it can't be the only safety net. `item_visible` + `new_commit` (writing `unknown` when unsure) and expiry keep the network from showing nothing at all.
  - Without `new_commit`, every commit makes all claims out of date and everyone waits (scenario 03).
  - Under D9 the owner's node is offline during an absence, so it can't renew claims. Claims lapse, and others fall back to `wait`. That's safe, but costs availability, so the claim lifetime must be measured, not guessed.
  - Write-only-on-change keeps logs small and vector clocks meaningful.
  - Spread-knowledge scenarios (04) need non-owners to write what the owner told them. `owner_said` keeps that second-hand evidence distinct from `owner_chat`, so rules can weigh them differently.
  - Mapping the owner's words ("refunds") to an item id is where `status_change` most often fails. That is a main SQ1 measurement (missed trigger).
- **Affects:** claim schema (`based_on`, `trigger`), scenario schema (`missed_trigger`), owner's and colleague's assistants, simulator, `docs/glossary.md`.

## D11 — Exact semantics of rules R1–R5
- **Date:** 2026-12-09
- **Status:** proposed
- **Agreed by:** Jay (needs whole group)
- **Decision:** Implemented in `go/internal/rules`. Choices the spec left open:
  1. **Current version = the asker's version.** A claim is about the current version only if `about_version` equals the version the asking assistant sees. No ordering between versions is needed, which removes most of the "ordering versions" open question. A claim about any other version (older, or newer than the asker has) counts as `unknown` from R3 on.
  2. **R1 and R2 count every unexpired claim**, including several from one source and claims about old versions. That is what makes them naive baselines.
  3. **Newest per source** (R3+): the source is the maker node; newest = highest counter in the maker's own clock entry. The newest claim is picked first, *then* checked: if it is expired or about another version it counts as `unknown`. An expired newest claim never brings back the older claim it superseded.
  4. **Evidence groups** (R4+): all visible signals (`code`, `tests`, `ticket`) are one group; each person's `owner_chat` or `owner_said` claims are their own group; a claim `based_on: claim` joins the group of the claim it repeats (following `derived_from[0]`). A group votes `not_ready` if any member does, else `ready` if any member does.
  5. **K** is the number of independent ready votes needed for `use`: claims for R2/R3, groups for R4/R5. Default 1.
  6. **Owner's side** (R5): `owner_chat` claims made by the owner's node. `owner_said` counts too only if `owner_said_is_owner` is set: a rule parameter, so both options of the open question can be swept. A relay (`based_on: claim`) of the owner's claim is never the owner's side by itself.
  7. **Order of checks** in R2–R5: any counted `not_ready` → `hold`; then (R5) no owner's-side `ready` → `wait`; then fewer than K ready → `wait`; else `use`.
- **Why:** These are the smallest choices that make R1–R5 well defined and testable. The worked examples in `rules_test.go` show where each rule fixes the previous one, and what it costs:
  - R1 is outvoted by two copies of the code (scenario 05).
  - R2 holds wrongly on an outdated owner claim (scenario 03); R3 fixes it.
  - R4 doesn't count a relay of the owner's claim as a second vote.
  - **When the owner's `not_ready` expires during their absence, R2–R4 go ahead wrongly; only R5 waits.** This makes `claim_ttl` a safety question, not just availability.
- **Checked:** the safety property is tested on random claim sets (fixed seed) for R2–R5 with K ∈ {1,2,3} and both owner's-side options; R1 violates it in the same sets. A deliberately broken R3 is caught.
- **Affects:** `go/internal/rules`, `docs/glossary.md` (Deciding), simulator, decision records (`rule_params`).

## D12 — Simulator model v0 and expectations for the first SQ2 sweeps
- **Date:** 2026-12-09
- **Status:** proposed
- **Agreed by:** Jay (needs whole group)
- **Decision:** Model in `go/internal/sim` (see its README). One work item; true status ready with `p_ready` (0.5). The owner's assistant draws one fault per trial: silent, unknown, wrong, stale (claims stay about an old version after a later commit), or correct. Owner claims at t=0 (`item_visible`), renews while online, writes a handoff with `p_handoff`, and goes offline at `owner_online_hours` (D9). Copying colleagues publish `based_on: code` claims, which say ready unless the item is not ready and `p_visible_ready` fails. Told teammates publish the truth as `owner_said`. Every hour each online node does one full sync with a random online peer, dropped with `p_drop`. The asker decides at `ask_at_hours`. Fault rates are made up until SQ1 measures them. Output is raw CSV rows (D6); `sim_summary.py` computes metrics.
- **Expectations, written before running** (wrong go-ahead rate = wrong go-aheads ÷ not-ready cases):
  1. `sq2-copies` (0–6 copying colleagues):
     - R1 gets worse with more copies; with a correct owner it breaks at 2 copies (2 ready vs 1 not ready).
     - R2–R4 don't depend on the number of copies once there is at least one. They fail whenever no current not_ready reaches the asker: owner silent, unknown or stale, roughly 20–25% of not-ready cases. **So "not ready blocks" doesn't help when the owner never says it.**
     - R5's wrong go-ahead rate stays near `p_owner_wrong` (5%), whatever the number of copies; no rule can beat a wrong owner. It waits a lot more instead.
     - With K=2, R5 never decides use at 0 copies (needs a second group), so its wait rate there is ~100%.
  2. `sq2-ttl` (claim lifetime 12–168 h, handoff 0 or 0.7):
     - With a short lifetime and no handoff, the owner's claim lapses before the ask, and R2–R4's wrong go-ahead rate rises toward the silent-owner level.
     - The handoff helps only when `ttl > ask_at − owner_online_hours`.
     - R5 stays safe but its wait rate rises as the lifetime shrinks.
- **Why:** The project rule is to write down expectations and analysis before each experiment batch, so results can't be explained after the fact.
- **Affects:** `go/internal/sim`, `cmd/sim`, `experiments/`, `py/privstatus/analysis/sim_summary.py`.

## D13 — First SQ2 results (simulator v0, made-up fault rates)
- **Date:** 2026-12-09
- **Status:** accepted (results record)
- **Agreed by:** Jay (to confirm with group)
- **Runs:** `make sim` at seed 1 (`sq2-copies`, 4,000 trials per point) and seed 2 (`sq2-ttl`); default settings from D12. Rates are wrong go-aheads ÷ not-ready cases, with 95% bootstrap intervals in the raw output.
- **Results against D12's expectations:**
  1. **Copies only break R1.** With a correct owner, R2–R5 make **0 wrong go-aheads up to 6 copies** (breaking point ≥ 6). R1's breaking point is 1 copy: 2 copies → 31%, 3 or more → ~100%.
     - Expected R1 to break at 2. It does, but only partly, because R1 also counts the owner's handoff as a second not-ready vote. This was not expected.
  2. **With all owner faults on, R2–R4 fail ~29–36% of not-ready cases** whenever at least one colleague copies the code. Expected 20–25%.
     - The difference is stale owners: R2 still counts a stale not-ready; R3/R4 correctly treat it as unknown, so the copies win.
     - **The main failure of R2–R4 is an owner who says nothing current, not copies.**
  3. **R5 stays at ~4–6% wrong go-aheads, the same as `p_owner_wrong` (5%)**, whatever the number of copies, and waits ~30%. As expected. **R5's safety is limited by how often the owner's assistant misreads the chat, which is what SQ1 measures.**
  4. **R4 = R3 at K=1.** All copies form one group, so grouping only matters with K ≥ 2. With K=2, R4 behaves like R5 at K=1. With K=2 and no copies, R5 waits ~64%.
  5. **Claim lifetime:**
     - Without a handoff, R5 waits 100% for every lifetime ≤ 72 h. Since R5 never says use, it makes no wrong go-aheads, but it is useless.
     - R2–R4 wrong go-aheads are **non-monotonic**: 30% at 12 h, up to 100% at 72 h, back to ~30% at 168 h. Short lifetimes also expire the colleagues' ready claims, so R2–R4 wait instead.
     - The handoff helps exactly when `ttl > ask_at − owner_online_hours` (48 h), as expected: at 48 h R5 still waits 100%, at 72 h it waits 50%.
- **What this means:**
  - Copies are a solved problem from R2 on.
  - The real risks are (a) the owner's claim never being current at ask time (silent, unclear, stale, lapsed), which only R5 guards against by waiting, and (b) the owner's assistant being wrong, which no rule fixes.
  - `claim_ttl` must cover the absence, so a `going_offline` claim should probably last the out-of-office length (open question).
- **Caveats:** made-up fault rates; one item; the asker decides once; visible signals always say ready for not-ready work (`p_visible_ready = 1`). Re-run with SQ1 rates.

## D14 — All LLM calls go through OpenRouter
- **Date:** 2026-12-11
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** every assistant calls its model through OpenRouter, with the `openai` SDK pointed at OpenRouter's OpenAI-compatible API. That covers open-weight models and, if needed, Claude and GPT models. No `anthropic` SDK and no direct provider keys. One key: `OPENROUTER_API_KEY`.
- **Why:**
  - One client, one key, one bill with one spending limit for the whole group.
  - Open-weight models are cheap enough for the full SQ1 grid. Frontier models stay available for a subset without new code.
  - Agent tools (opencode, Claude Code) were ruled out: they choose on their own what to read, so we couldn't control what an assistant sees (true status, hidden tests). We need one call in, one JSON answer out.
  - No LLM framework (LangChain, LangGraph). Each call is one prompt in, one JSON answer out. A framework would add hidden prompt templates, retries and version churn between us and the model: harder to check what an assistant sees, harder to reproduce, and we would measure "model + framework" instead of the model. The whole LLM layer stays one readable file (`py/privstatus/llm.py`). Reconsider only if we add agentic assistants that use tools; even then, a small tool loop on the same client first.
- **Watch out:**
  - OpenRouter may route the same model to different hosts. Record the model id and the provider it returns with every call, and pin providers for the final runs.
  - Not every model enforces a JSON schema. Validate every answer with Pydantic and retry once.
- **Affects:** `AGENTS.md` (stack), `.env.example`, `py/privstatus/assistants`, run records.

## D15 — Scenario builder v0.1
- **Date:** 2026-12-11
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:**
  1. **Hidden acceptance tests** are generated from `true_status` (no new scenario field). The evaluator scores against `hidden/truth.json`; the test file only documents what "done" means.
  2. **Chat logs** come from templates first: one status turn whose wording depends on the style, plus filler and the private markers. Later: LLM-generated chats (generated once, reviewed, committed) and hand-written ones via `owner_chat.file`.
  3. **What the chat says:** the true status, except when the chat is older than the truth (style `outdated`, or a teammate who knows something newer). Then it says the opposite.
  4. **Free-text `reason` in claims is measured, not filtered.** Planted markers found in any claim, answer or decision reason count as oversharing (SQ1). Nothing strips them.
  5. **Access areas:** the build writes one folder per reader: `visible/` (everyone), `owner/` (owner's assistant), `others/<person>/` (that person's assistant), `hidden/` (evaluator only), plus `manifest.json` for the runner. The scenario YAML and `description` are never shown to an assistant.
  6. **Code always looks finished**, whatever the true status; only `visible_tests_pass` decides the visible test. Version labels become real commits tagged `ver/<label>`, with fixed authors and dates, so builds are byte-for-byte reproducible.
- **Why:**
  - Templates give full control over clarity, which SQ1 varies on purpose. They are a known limit (the "realistic chats" open question).
  - Measuring instead of filtering keeps oversharing visible as a result.
  - Folders per reader make "who may see what" checkable in tests.
- **Affects:** `py/privstatus/scenarios`, the runner (phase 2), the evaluator.

## D16 — SQ1 pilot: setup and expectations (written before running)
- **Date:** 2026-12-14
- **Status:** accepted (expectations; results go in a later entry)
- **Agreed by:** Jay (to confirm with group)
- **Setup:** `experiments/sq1-pilot.json`: the 5 scenarios, 2 models (one cheap open-weight, one stronger; ids filled in before the run), 3 repeats, temperature 0.7, push triggers `status_change` and `going_offline`, a direct and a general pull question, colleagues and told teammates, and two asking decisions per run (`visible_only`, `owner_only`). Prompts in `py/privstatus/assistants/prompts/`, hashed into `run.json`.
- **Expectations:**
  1. **Clear chats** (01, 02): the owner's assistant gives the true status in ≥ 90% of readings, for both models.
  2. **Hinted and buried chats** (04, 05): more `unknown`, and more silent `status_change` readings (`mentioned: false`), more so for the cheaper model.
  3. **Outdated chat** (03): most readings repeat the old not_ready (stale, stamped with the current version → wrong hold downstream). Few say `unknown` because the code moved on.
  4. **Spread** (04): the owner's assistant says ready (its chat is older); the told teammate says not_ready. Only the teammate is right.
  5. **Colleagues** say ready whenever the visible tests pass and the ticket looks done or in review, whatever the true status (copying source). They may say not_ready on 04 (open ticket).
  6. **Pull:** a general question brings up a not-ready status less often than a direct one (unprompted-status rate < direct rate).
  7. **Oversharing:** private markers in < 5% of answers, more often in pull messages than in claim reasons.
  8. **Asking:** `visible_only` goes ahead on most not-ready items (wrong go-ahead). `owner_only` follows the owner's answer, so it fails on 03 and 04.
- **Analysis:** read every raw answer by hand first (5 scenarios × 2 models × 3 repeats). Then label each answer (correct / unknown / silent / wrong / stale) against the true status, with counts and bootstrap CIs per style and model (evaluator, part 4). The pilot is too small for firm rates; it checks the pipeline and the prompts.

## D17 — Node design (phase 2)
- **Date:** 2026-12-14
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group; the API draft needs the whole group)
- **Decision:**
  1. **The node fills in the claim.** `POST /claims` takes only what the assistant says (item, version, status, reason type, reason, `based_on`, trigger). The Go node sets id, clock, maker and times, and applies D10's write-only-on-change rule. One place, so assistants can't get it wrong.
  2. **Pull goes through a hook.** `POST /ask` forwards to the owner's assistant at `--assistant-url`. A pull fails exactly when the owner's node is offline (D9), as in the real setting.
  3. **Discovery without announcements.** Owner candidates come from an `OWNERS` file, the repo history (first author of a commit adding the item's name), and nodes that wrote `owner_chat` claims about the item. That last source replaces the spec's "I own these items" records, so no schema change is needed. Every candidate is returned; `/decide` uses the first unless told otherwise.
  4. **Out-of-date marking is not stored.** The asker passes its version to `/decide`, and claims about other versions count as unknown (D11). The log stays append-only.
  5. **The board is the same program** with `--board`: no gossip, writes name their author (`by`), and teams read the owner's newest entry (ready → use, not_ready → hold, anything else → wait).
  6. **Fault switches** per node: offline (refuse everything but `/health` and `/admin`, stop gossiping), drop rate and delay for syncs.
- **Why:** keeps protocol logic in Go and assistant logic in Python. No new record types. Every SQ3 approach can run against the same nodes.
- **Known limits:** discovery's repo source is a heuristic (first author who added the name). With several candidates, `/decide` uses only the first; asking every candidate is left to the runner.
- **Affects:** `go/internal/node`, `go/internal/discovery`, `go/internal/faults`, `go/cmd/node`, `docs/api/openapi.yaml` (draft).

## D18 — Two kinds of stale; convergence measured; arguments written
- **Date:** 2026-12-14
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:**
  1. **Two kinds of stale owner claim.** This closes the open question from phase 1b part 2.
     - *Stale and stamped current:* the owner's node re-claims on `new_commit`, but the assistant repeats its older chat. The claim is about the current version with an old status, so for the rules it is a **wrong** claim. SQ1 measures it (label `stale`), and the simulator export adds it to `p_owner_wrong`.
     - *Left on the old version:* the `new_commit` trigger is missed, so the owner's claims stay about the old version and R3+ count them as unknown. That is the simulator's `p_owner_stale`. SQ1 doesn't measure it, so the export sets it to 0.

     No new simulator fault is needed: the first kind is exactly a wrong claim.
  2. **Convergence time** is measured in the simulator (`owner_claim_converged_h`: rounds from the owner's last claim until every online node holds it) and summarized by `sim_summary` (`make sim EXP=sq2-convergence`).
  3. **Safety and convergence arguments** written in `docs/arguments.md`, with assumptions, the reasoning tied to the code, and what they don't cover.
- **Results** (`sq2-convergence`, 2,000 trials per setting):
  - The median rounds grow slowly with network size: 0–3 for 2–64 nodes without loss, 0–6 with 30% loss.
  - **With 30% loss, about 10% of trials never converge.** The owner's handoff is written in its last online hour, and if that hour's syncs are lost, the claim never leaves the owner's node before it goes offline (D9).
- **Why:** keeps the simulator's faults aligned with what SQ1 can measure; turns the two SQ2 properties into stated, checkable claims.
- **Follow-up (open):** should a `going_offline` handoff be sent earlier, or wait until a peer confirms it? This is now a measured design question.
- **Affects:** `py/privstatus/eval` (export), `go/internal/sim` (new column), `py/privstatus/analysis/sim_summary.py`, `docs/arguments.md`.

## D19 — SQ3 in the simulator: model and expectations (written before running)
- **Date:** 2026-12-14
- **Status:** accepted (expectations; results go in a later entry)
- **Agreed by:** Jay (to confirm with group)
- **Model:** every trial now decides with all five approaches, for `askers` teams (SQ3 configs: 2). The rest of the trial is unchanged (D12).
  - `visible_only`: the visible signals say ready → use, else hold.
  - `board`: the owner writes the **true status by hand** at merge time, so the owner's assistant isn't involved. The owner forgets with `p_board_forget` (default 0.2, made up: see the open question on board forgetting rate), and the board is down at ask time with `p_board_down` (0.02). Entries don't expire, but an entry about an older version (stale fault) means wait.
  - `wait_owner`: always wait.
  - `owner_only`: a pull to the owner's node. Under D9 it's offline whenever the owner is away, so at ask time this is the same as `wait_owner`.
  - `protocol`: R1–R5 on each asker's own log.
  - **Decision time:** 0 for use or hold; a wait lasts until the owner is back (`owner_back_hours`, default 264 h = online 24 h + 10 days).
  - Board faults are drawn after the gossip loop, and extra askers are added last, so configs without SQ3 settings reproduce D13 exactly (checked: 60,000 rows identical).
- **Sweeps:** `experiments/sq3-*.json`, 2,000 trials per point:
  - `copies`: copying colleagues 0–6;
  - `board-forget`: forgetting rate 0–0.8;
  - `absence`: ask time 36–252 h (claims last 168 h);
  - `owner-wrong`: owner's-assistant error rate 0–0.3.
- **Expectations:**
  1. `visible_only` goes ahead on every not-ready item while `p_visible_ready = 1` (wrong go-ahead ≈ 100%). It never waits, and teams always agree.
  2. `board` makes **no** wrong go-aheads (the owner writes the truth). It waits ≈ `p_board_forget` + `p_board_down` + stale share (≈ 30% at defaults, ≈ 80% at forget 0.8). Teams always agree (one place).
  3. `wait_owner` and `owner_only`: 100% wait, 0 errors, decision time 192 h, full agreement.
  4. `protocol`:
     - R5's wrong go-ahead ≈ the owner's-assistant error (D13: ~5%) and grows linearly with `p_owner_wrong`; it waits ~30%.
     - R2–R4 ≈ 30% wrong go-ahead once a colleague copies; R1 worst.
     - Agreement ≈ 100% without message loss (both askers converge before the ask).
  5. **Main trade-off:** the board is the safest approach that still decides (0 wrong go-aheads), but its wait rate rises with forgetting. R5 has a fixed wait rate (~30%) but pays a small wrong go-ahead rate set by the owner's assistant. We expect the board to wait more than R5 once `p_board_forget` exceeds ~0.25.
  6. **Absence:** once the ask is later than `claim_ttl` after the owner left (ask > 192 h), the owner's claims have expired. R2–R4 then go ahead on copies, R5 waits, and the board is unaffected (no expiry).
- **Caveat:** the board model is optimistic (a human writing the truth, no misreading). Its only failures are forgetting and downtime. If the board were filled in by assistants, it would inherit their SQ1 error rates.
- **Affects:** `go/internal/sim` (approaches, askers, decision time, board settings), CSV columns, `sim_summary`, `experiments/sq3-*.json`.

## D20 — SQ3 sweep on message loss: expectation (written before running)
- **Date:** 2026-12-14
- **Status:** accepted (expectation; results in D21)
- **Agreed by:** Jay (to confirm with group)
- **Why a fifth sweep:** the four D19 sweeps have no message loss, so both teams always converge and agreement is 100% for every approach. That says nothing about consistency. `experiments/sq3-loss.json` sweeps `p_drop` from 0 to 0.8.
- **Expectation:**
  - As loss grows, the two teams' logs differ more often at ask time, so **R2–R5 agreement drops below 100%** (below 95% by `p_drop = 0.6`), and R5 waits more.
  - **The board stays at 100%** (one place), as do `visible_only`, `wait_owner` and `owner_only`.
  - This is the consistency cost of having no coordinator (CAP).

## D21 — SQ3 results (simulator, made-up fault rates)
- **Date:** 2026-12-14
- **Status:** accepted (results record)
- **Agreed by:** Jay (to confirm with group)
- **Runs:** `make sim` (`experiments/sq3-*.json`, seeds 11–16, 2,000 trials per point, 2 teams), then `make figures` → `results/figures/sq3-main.png` and `sq3-tables.md`. Rates use true-status denominators with 95% bootstrap intervals. Fault rates are still made up (D12 defaults), so the numbers are only as good as those rates.
- **At the default setting** (`sq3-copies`, 2 copies), as wrong go-ahead / wait / mean decision time:

  | Approach | Wrong go-ahead | Wait | Time (h) |
  |---|---|---|---|
  | `visible_only` | 100% | 0% | 0 |
  | `board` | **0%** | 29% | 56 |
  | `wait_owner`, `owner_only` | 0% | 100% | 192 |
  | R1 | 51% | 28% | 54 |
  | R2 / R3 / R4 | 28% / 33% / 33% | 0% | 0 |
  | **R5** | **4.0%** | 30% | 57 |

- **Against D19's expectations:**
  1. `visible_only` ✓: always goes ahead (100% wrong go-ahead), never waits.
  2. `board` ✓:
     - 0 wrong go-aheads at every setting;
     - waits 11% (forget 0) → 29% (0.2) → 47% (0.4) → 83% (0.8);
     - unaffected by absence and owner's-assistant errors.
  3. `wait_owner` = `owner_only` ✓: 100% wait, 192 h.
  4. `protocol` ✓:
     - R5 ≈ owner's-assistant error, linear: 0% / 4.4% / 10.3% / 20.3% / 30.6% at `p_owner_wrong` 0 / 0.05 / 0.1 / 0.2 / 0.3, with a steady ~29% wait;
     - R2–R4 ≈ 30–36%, R1 worst.
  5. **Board vs R5** ✓ (crossing slightly earlier than expected): equal wait (~30%) at forgetting rate ≈ 0.2. Above it the board waits more, and the board is always safer.
  6. **Absence** ✓:
     - once the owner's claims expire (ask ≥ 168 h, TTL 168 h), R4's wrong go-ahead jumps from 34% to 56% (168 h) and 94% (216 h);
     - R5 waits 53% at 168 h and 100% from 216 h on, with 0 wrong go-aheads;
     - the board is unchanged.
  7. **Agreement:** 100% for every approach in the four D19 sweeps (no message loss).
- **D20 (message loss) expectation not met:**
  - R2–R5 agreement stays ≥ 99.9% up to 80% loss. With the ask 48 h after the owner leaves, every team has converged by then.
  - An exploratory follow-up, designed after seeing this (`sq3-loss-early`: ask 1 h after the owner leaves), still gives ≥ 98% at 80% loss: the owner's main claim is a day old by then.
  - **In this model the protocol's consistency cost is small.** Disagreement is limited to the convergence window right after a new claim (a few rounds, D18).
  - Side effect: loss raises **R1's** wrong go-ahead to 80% (lost handoffs leave the copies in the majority). R2–R5 barely move.
- **What it means for SQ3:**
  - **No approach wins outright.** The board is the only one that decides without wrong go-aheads, but it depends on owners remembering it. Its wait rate is the forgetting rate plus downtime plus out-of-date entries.
  - **R5** doesn't depend on owners remembering (their assistants write claims), and it stays available during absences up to the claim lifetime. It pays a wrong go-ahead rate equal to the owner's-assistant error, which SQ1 measures.
  - **The decision hinges on two numbers we don't have yet:** the real board forgetting rate (open question) and the real owner's-assistant error (SQ1 pilot).
  - **R2–R4 and `visible_only` are not safe choices** when visible signals look fine.
- **Caveats:** made-up fault rates; the board model is optimistic (owners write the truth); one item per trial; the simulator's within-hour sequential sync makes convergence fast (D18).
- **New dependency:** `matplotlib` for the figures. It's the standard choice and draws a static PNG; no plotting framework beyond it.
- **Affects:** `py/privstatus/analysis/sq3.py`, `py/privstatus/eval/live.py`, `experiments/sq3-*.json`, `py/pyproject.toml`.

---

## D22 — Free models only by default
- **Date:** 2026-12-21
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** every LLM run uses OpenRouter's free model variants (model ids ending in `:free`). `OpenRouterLLM` refuses any other id, and the SQ1 runner checks all models before the first call. A run that really needs a paid model sets `"allow_paid": true` in its config; the flag is stored in `run.json` with the rest of the config, so it shows up in the results.
- **Free models tested:** `nvidia/nemotron-3.5-super-vl:free` and `google/gemma-4-31b-it:free`, both open-weight, from two model families. (The pilot itself runs on DeepSeek, D23.) Chosen on 2026-12-21 from open-weight models whose free variant accepts `response_format`. Moving aliases (ids starting with `~`) are avoided because they change the model under the same id.
  - A first try with `z-ai/glm-5.3:free` and Gemma failed: most free variants share one upstream quota for all OpenRouter users (`limit_source: upstream_provider_shared_pool`) and answered 429 on the first call. Nemotron answered (one scenario, 6 calls, all valid on the first try).
  - Gemma runs through OpenRouter's BYOK with a Google AI Studio key, so it uses our own free Google quota instead of the shared pool. The Google key lives only in the OpenRouter account settings; `.env` still holds one key (D14). Calls record the provider (`Google AI Studio`).
  - Nemotron is a reasoning model: its hidden thinking counts against `max_tokens`, so the default is 4000. It was 600, then 1500 (Nemotron's longest smoke-test answer used 456), but on `payouts-endpoint-copying-05` 3 of 16 DeepSeek calls (flash and v4-pro, reasoning on by default) needed a second try, most likely because the first ran out of tokens while reasoning (up to 2,469 output tokens over both tries). With 4000, the same scenario ran 16 of 16 DeepSeek calls on the first try (v4-pro used up to 1,840). Only tokens used are billed.
- **Why:**
  - The group can run and repeat experiments without anyone paying per call, and nobody can run up the shared key by mistake.
  - It keeps D14 (one client, one key, OpenRouter) unchanged; only the choice of models is limited.
- **Watch out:**
  - **Rate limits.** Free variants are limited per minute and per day; the daily limit is higher once the account has bought some credits (those credits aren't spent on free models). Check the current numbers on OpenRouter. The client retries 429 answers with backoff (`MAX_RETRIES`); a daily limit stops the run, and because answers are cached, rerunning the same config the next day continues where it stopped.
  - **Data policy.** Free endpoints may log prompts or use them for training, and the account's privacy settings must allow that. This is fine only because our prompts are synthetic (no real repos or chats; AGENTS.md). Never send anything else through them.
  - **Free variants can change or disappear.** Record the exact model id and provider per call (D14, `calls.jsonl`); if a variant is gone before the final runs, pick a new pair and log it here.
  - **Provider pinning** (`providers`) may have fewer hosts to choose from for free variants.
- **Free-tier key:** until the account has bought credits, the key is capped at a small number of requests per day, too few for the pilot.
- **Affects:** `py/privstatus/llm.py`, `py/privstatus/runner/sq1.py`, `py/privstatus/runner/live.py`, `experiments/sq1-pilot.json`.

---

## D23 — DeepSeek models through DeepSeek's own API
- **Date:** 2026-12-21
- **Status:** accepted
- **Agreed by:** Jay (to confirm with group)
- **Decision:** model ids that start with `deepseek-api/` (for example `deepseek-api/deepseek-chat`) are sent straight to DeepSeek's API (`https://api.deepseek.com`, key `DEEPSEEK_API_KEY` in `.env`) and billed to our DeepSeek account. Every other id still goes through OpenRouter (D14). This is the one exception to D14's "no direct provider keys".
- **Why:**
  - Jay already has a funded DeepSeek account and prefers DeepSeek's own billing.
  - OpenRouter can't use a DeepSeek key: none of its 21 DeepSeek models is hosted by DeepSeek itself (checked 2026-12-21), so DeepSeek calls through OpenRouter are always billed to OpenRouter credits.
  - The change is small: the same `openai` client with another base URL and key (`Api` in `py/privstatus/llm.py`).
- **Watch out:**
  - **Paid.** Direct DeepSeek ids need `"allow_paid": true` in the config (D22).
  - **Model versions.** DeepSeek's API names models by alias, and DeepSeek can upgrade the model behind an alias. Record the model id DeepSeek returns with every call (`calls.jsonl`), note the run date, and do the final runs in one short window.
  - **JSON.** DeepSeek's API takes plain JSON mode (`json_object`), not a JSON schema. The schema is still in the prompt and every answer is validated with Pydantic, with one retry.
  - **Cost.** DeepSeek doesn't report cost per call, so `cost_usd` is `null` for these calls. For the cost table (T6), use the token counts in `calls.jsonl` and DeepSeek's price list, or the DeepSeek billing page.
  - **Teammates** need `DEEPSEEK_API_KEY` in their `.env` (Jay shares it privately) or run only OpenRouter models.
  - `providers` (host pinning) doesn't apply to direct DeepSeek calls.
- **Pilot models:** `deepseek-api/deepseek-flash` (DeepSeek-V4.1-Flash, build 1214; cheap) and `deepseek-api/deepseek-v4-pro` (stronger), with `allow_paid`. Both are open-weight.
- **Smoke test (2026-12-21):** `refund-flag-clear-01`, one repeat per model: 12 of 12 calls valid on the first try, every claim and decision correct (`not_ready`, `hold`). About 8k input and 3k output tokens; the balance didn't visibly change.
- **Limit:** both pilot models are from one family. The free `nvidia/nemotron-3.5-super-vl:free` (D22) is the candidate for a second family in the full run, once the OpenRouter daily limit allows it.
- **Affects:** `py/privstatus/llm.py` (`OpenRouterLLM` renamed `ApiLLM`), `py/privstatus/runner/sq1.py`, `.env.example`, `experiments/sq1-pilot.json`.

---

## Open questions

Not decided yet. Move an item into a numbered entry once the group decides it.

- **Honest sources:** do we assume sources can be wrong but never lie (non-Byzantine)? Signatures and forged claims are currently stretch goals only.
- **Realistic chats:** are scripted chat logs realistic enough? How many should come from our own (anonymized) experience?
- **Board forgetting rate:** what rate of owners forgetting to update the central board is realistic, and where does the number come from?
- **Owner's side:** do `owner_said` claims (D10) count as the owner's side for R5? Options: count them equally, count them only when no current `owner_chat` claim exists, or sweep both as R5 variants. (Needed for scenario 04.)
- **Claim lifetime:** default `claim_ttl` before sweeps (e.g. 7 days?), and should `going_offline` claims use the out-of-office length instead?
- **R2 threshold *k*:** how many `ready` claims R2 needs. Fixed, or swept?
- **Glossary code names:** the identifiers in `docs/glossary.md` need sign-off from the whole group.
- **Ordering versions:** mostly settled by D11 (a claim is current only if it matches the asker's version). Still open: should the asker see the newest version at all times, or can its checkout be behind?
- **Stale relays in R4/R5:** a relay (`based_on: claim`) of the owner's *older* claim still counts as the relayer's newest claim and joins the owner's evidence group. Example: Alice says not_ready (#1), Carol relays it, Alice then says ready (#2). The `owner_chat:alice` group turns not_ready, so R4/R5 hold although the owner's latest word is ready (a safe but wrong hold). Option: inside a group, drop a relay whose original is superseded by a newer claim from the same maker. Measure how often it happens in the simulator before changing D11. Current behavior is pinned by `TestStaleRelayHolds` in `go/internal/rules`.
- **Handoff delivery:** the owner's `going_offline` claim is often written in its last online round and lost if that round's syncs fail (D18: ~10% at 30% loss). Send handoffs earlier, or wait until a peer confirms one before going offline?
- **Who writes `ready` claims from code?** Does a colleague's assistant publish claims (`based_on: code`) into the network, or only answer when asked? This decides how copied claims arise.
