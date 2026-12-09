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
- **Who writes `ready` claims from code?** Does a colleague's assistant publish claims (`based_on: code`) into the network, or only answer when asked? This decides how copied claims arise.
