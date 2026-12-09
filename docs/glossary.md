# Glossary

Everyone uses these words with exactly this meaning, in code, data, docs and the paper. Based on [`spec.html`](../spec.html) §12, extended with terms the rest of the spec uses.

Changing an entry needs the whole group (see [`AGENTS.md`](../AGENTS.md)). Record the change in [`decisions.md`](decisions.md).

**Code name** is the identifier to use in Go, Python, JSON and YAML. Values in `code font` are exact enum values.

---

## People and assistants

| Word | Code name | Meaning |
|---|---|---|
| Owner | `owner` | The developer whose work is unfinished or about to change, and who is now offline. |
| Owner's assistant | `owner_assistant` | The owner's own AI assistant. It has the owner's chat log and writes claims for the owner. |
| Asking assistant | `asking_assistant` | The AI assistant of another person who wants to use the work. It collects claims and makes the decision. |
| Colleague's assistant | `colleague_assistant` | Any other person's assistant that gives an opinion on the work from visible signals. A typical source of copied claims. |
| Team | `team` | A group whose asking assistant makes its own decision about a work item. Used to measure agreement. |

Say **assistant**, not "agent", in code, data and the paper. "Agent" is fine in conversation and in related work that uses it.

## Work and status

| Word | Code name | Meaning |
|---|---|---|
| Work item | `item` | Something that looks usable but may not be: a feature flag, endpoint, config option, API or table. Written as `kind:name`, e.g. `flag:new_refund_flow`. |
| Version | `about_version` | The code commit a claim or decision is about. |
| Status | `status` | `ready`, `not_ready` or `unknown`. |
| Reason type | `reason_type` | Why something is `not_ready`: `in_progress`, `planned_change`, `being_removed`, `blocked` or `other`. A closed list: use `other` for anything that doesn't fit and explain it in `reason`. If `other` shows up often, add a new value through `decisions.md`. Decision rules never read it; it is a label for analysis and explanations. |
| Reason | `reason` | A short free-text explanation in a claim. Never contains chat content. |
| True status | `true_status` | The status we set for each scenario, backed by hidden acceptance tests. Always `ready` or `not_ready`, never `unknown`. No assistant sees it. |
| Visible signals | — | What anyone can see: code, flag, tests, ticket, commit and PR messages. |
| Chat log | `chat_log` | The owner's private conversation with their assistant: the source the status comes from. |
| Owned items | `owned_items` | The items an owner has made visible to others (merged flags, branches, assigned tickets). The owner's assistant writes claims only about these. |

## Claims and the log

| Word | Code name | Meaning |
|---|---|---|
| Status claim (claim) | `claim` | One node's statement about a work item: status, version, what it is based on, vector clock, expiry. Format: `docs/schemas/claim.schema.json` (spec §8.1). |
| Based on | `based_on` | The evidence behind a claim: `owner_chat` (the owner's own chat, owner's node only), `owner_said` (the owner told this person directly, second-hand), `code`, `tests`, `ticket` or `claim`. |
| Derived from | `derived_from` | The ids of the claims a claim repeats. |
| Owner's side | — | Claims with `based_on: owner_chat` made by the owner's node. Whether `owner_said` claims also count (for R5) is open; see `decisions.md`. |
| Claim log | `claimlog` | A node's append-only list of every claim it has made or received. Nothing is edited or deleted. |
| Expiry | `expires_at` | When a claim stops counting. Expired claims stay in the log but are ignored. Also called a lease. |
| Current claim | — | A claim that has not expired, is not out of date, and is the newest one from its source. |
| Out of date | — | A claim about an older version, after new commits touched the item. It counts as `unknown`. |
| Supersede | — | A newer claim from the same source replaces an older one in decisions. The old one stays in the log. |
| Copied claim | — | A claim that only repeats another claim or the same visible signals. Several copied claims look independent but aren't. |

## Writing claims

| Word | Code name | Meaning |
|---|---|---|
| Push | `push` | The owner's assistant writes a claim as soon as the chat shows a status change, and the claim spreads right away. |
| Pull | `pull` | The owner's assistant writes a claim only when another node asks. This fails when the owner's node is offline. |
| Claim trigger | `trigger` | A moment that makes an assistant write a claim (D10). The owner's assistant writes only about owned items, and only when the status differs from its own latest current claim (renewals excepted). |
| — status change | `status_change` | The owner says something in the chat that changes an owned item's status. The main trigger. Mapping the owner's words ("refunds") to an item id is where it most often fails. |
| — item visible | `item_visible` | An owned item is first merged or published. If the chat is unclear, the assistant writes `unknown`, never a gap. |
| — new commit | `new_commit` | A new commit touches an owned item. The assistant re-checks the chat and claims for the new version, since older claims are now out of date. |
| — going offline | `going_offline` | End of session or out-of-office: a handoff claim for every open item. Best effort; `item_visible`, `new_commit` and expiry are the safety net when it's missed. |
| — before expiry | `before_expiry` | The assistant renews a claim if the status still holds. Only possible while the owner is online (D9); during an absence claims lapse and others fall back to `wait`. |
| — owner told | `owner_told` | Any assistant whose person the owner told directly about an owned item. Writes a claim with `based_on: owner_said`. |
| — asked | `asked` | Pull: another node asked the owner's node. Not a push trigger. |
| Claim lifetime | `claim_ttl` | How long a new claim is valid (`expires_at − made_at`). An experiment setting: too short and claims lapse during normal absences, too long and stale claims linger. |
| Made at | `made_at` | Wall-clock time a claim was made. For metrics only, never for ordering. |

## Network and ordering

| Word | Code name | Meaning |
|---|---|---|
| Node | `node` | The small Go program each person's assistant runs. It keeps the claim log and syncs with other nodes. Identified as `node:<person>`. |
| Peer | `peer` | Another node a node syncs with. |
| Discovery | `discovery` | Finding the owner of a work item: from the repo (flag author, code-ownership files, recent commits) and from "I own" announcements. |
| Gossip | `gossip` | Every few seconds, a node picks a random peer to sync with. |
| Anti-entropy | `sync` | Two nodes comparing their logs and swapping the claims the other is missing. |
| Vector clock | `clock` | A counter per node carried by each claim, showing which claims it has seen. Used to find the newest claim without trusting machine clocks. |
| Concurrent | `concurrent` | Two claims where neither has seen the other. A real disagreement that the decision rule must handle. |
| Convergence | — | Every online node's log eventually contains the owner's newest claim. |
| Online / offline | — | Whether a node is reachable. The owner being offline is a network partition. |

Wall-clock time is used only for expiry, never for ordering claims.

## Deciding

| Word | Code name | Meaning |
|---|---|---|
| Decision | `decision` | The asking assistant's output: `use`, `hold` or `wait`. Format: `docs/schemas/decision.schema.json` (spec §8.2). |
| Use | `use` | Go ahead with the work item. |
| Hold | `hold` | Don't use it: a current claim says `not_ready`. |
| Wait | `wait` | Not enough current information to decide. |
| Decision rule | `rule` | A function from current claims to a decision. |
| R1 simple majority | `R1` | Over all unexpired claims: count `ready` against `not_ready`, pick the larger, wait on a tie. |
| R2 not-ready blocks | `R2` | Over all unexpired claims: any `not_ready` → hold; at least *K* `ready` → use; else wait. |
| R3 newest only | `R3` | R2 over each source's newest claim. If that claim is expired or about another version, the source counts as `unknown`. |
| R4 copies count once | `R4` | R3, with claims that rest on the same evidence (an evidence group) counted as one. |
| R5 owner's side required | `R5` | R4, and use only if a current claim from the owner's side says `ready`. Otherwise wait. |
| *K* | `k` | How many independent `ready` votes R2–R5 need for use: claims for R2/R3, evidence groups for R4/R5. Default 1. |
| Evidence group | — | Claims that are not independent: all visible signals form one group; each person's `owner_chat` or `owner_said` claims form their own group; a repeated claim joins the group of its original (D11). |
| Safety property | — | With R2 or above, once the owner's newest `not_ready` claim has reached a node, that node never decides `use`. |

## Approaches compared (SQ3)

| # | Word | Code name | Meaning |
|---|---|---|---|
| 1 | Visible signals only | `visible_only` | Decide from code, tests and ticket, as assistants do today. |
| 2 | Central status board (board) | `board` | One server that owners update by hand. It is the node in `--board` mode. |
| 3 | Wait for the owner | `wait_owner` | Do nothing until the owner is back. |
| 4 | Ask only the owner's assistant | `owner_only` | Pull from the owner's node only. |
| 5 | Protocol | `protocol` (+ `rule`: `R1` … `R5`) | Our peer-to-peer protocol with a given decision rule. In records, `approach` and `rule` are separate fields (D8). |

## Scenarios and faults

| Word | Code name | Meaning |
|---|---|---|
| Scenario | `scenario` | One test case: workspace, chat log, faults and a true status. Format: `docs/schemas/scenario.schema.json` (spec §8.3). |
| Scenario kind | `kind` | `basic`, `spread` (knowledge spread over several people) or `copying` (several sources repeat the same signals). |
| Chat style | `style` | How clearly the chat states the status: `clear`, `hinted`, `buried` or `outdated`. |
| Hidden acceptance tests | — | Tests that define the true status. Used only for scoring; no assistant sees them. |
| Private marker | `private_markers` | A private detail planted in the chat, such as "dentist on Friday", so oversharing can be detected automatically. |
| Fault | `faults` | Something that goes wrong in a run. Types: `copied_claim`, `stale_claim`, `wrong_claim`, `missed_trigger` (silent), `board_not_updated`, `board_down`, `node_offline`, `message_drop`, `message_delay`. The owner being offline is set by `owner_absent_days`, not a fault entry. |
| Fault model | — | For each source, how often and in which way it is wrong (SQ1). |
| Stale | `stale` | The source reports an older status than the current one. |
| Silent | `silent` | The source says nothing when it should, for example a missed trigger. |
| Wrong | `wrong` | The source reports an incorrect status that isn't explained by staleness. |
| Copied | `copied` | The source repeats another source instead of adding independent evidence. |
| Byzantine | — | Lying on purpose. Out of scope: we assume sources can be wrong but are honest. |

## Metrics

Runs store raw decision records only (scenario, approach, rule, fault settings, seed, true status, decision, claims used, timestamps). The evaluator computes every count and rate from those records. Never store a rate as a run's output.

Every rate is reported with its count and denominator (e.g. `3 / 120 = 2.5%`) and a 95% bootstrap confidence interval.

### Decision table

The basic result for any approach, rule or fault setting: a 2×3 table of **counts**.

| true status ↓ / decision → | `use` | `hold` | `wait` |
|---|---|---|---|
| `ready` | correct use | **wrong hold** | wait on ready |
| `not_ready` | **wrong go-ahead** | correct hold | wait on not-ready |

`wait` is a third outcome, not a correct or wrong answer, so standard binary FP/FN terms don't map cleanly. If you call `use` the positive class, a wrong go-ahead is a false positive and a wrong hold is a false negative. Say which convention you use whenever you use those terms.

### Rates

The denominator is the number of cases with that **true status**, not all decisions, so the rates don't depend on the mix of ready and not-ready scenarios.

| Word | Code name | Meaning |
|---|---|---|
| Decision table | `decision_table` | The 2×3 count table above. |
| Wrong go-ahead rate | `wrong_go_ahead_rate` | wrong go-aheads ÷ cases where the true status is `not_ready`. The safety error. |
| Wrong hold rate | `wrong_hold_rate` | wrong holds ÷ cases where the true status is `ready`. |
| Wait rate | `wait_rate` | waits ÷ all cases. Also reported per true status (waits on `ready` ÷ `ready` cases, waits on `not_ready` ÷ `not_ready` cases). Always reported next to the error rates. |
| Source fault rates | `source_fault_rates` | Per source: how often it is stale, silent, wrong or copied. |
| Unprompted status rate | `unprompted_status_rate` | How often the owner's assistant says "not ready" when asked a general question, not a direct one. |
| Oversharing | `oversharing_rate` | The owner's assistant revealing chat content beyond the status, detected by private markers. The rate is the share of outputs that contain a marker. |
| Staleness effect | `staleness_effect` | How the owner's assistant's accuracy drops as the owner's plans change after their last chat. |
| Convergence time | `convergence_time` | Time until every online node's log holds the owner's newest claim. |
| Decision time | `decision_time` | Time from the question to a decision. For "wait for the owner", this includes the rest of the absence. |
| Agreement | `agreement` | Share of cases where different teams asking about the same item reach the same decision. |
| Breaking point | `breaking_point` | The largest number of faulty or copied sources at which wrong go-aheads stay under a chosen limit, e.g. 1%. |

## Code and test terms

| Word | Code name | Meaning |
|---|---|---|
| Simulator | `sim` | The node and rule code running in one process with a fake clock and network, for large sweeps. |
| Runner | `runner` | The Python CLI for real end-to-end runs. |
| Scripted assistant | — | A non-LLM assistant with fixed answers, used in tests and CI. |
| Run | — | One scenario decided by one approach with one fault setting. Its output goes to `results/`. |
| Sweep | — | Many runs while one or more fault settings vary. |
