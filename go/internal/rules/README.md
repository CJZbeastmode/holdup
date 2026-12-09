# rules

The decision rules R1–R5: plain functions from the claims a node holds to one decision, **`use`**, **`hold`** or **`wait`**.

Every rule is a pure function: same input, same output, no network, no `time.Now()`, no randomness. The simulator runs them on a fake clock, and tests can replay any case exactly. Exact semantics are decision **D11** in [`docs/decisions.md`](../../../docs/decisions.md).

## Usage

```go
rule, _ := rules.Get("R4")
res := rule(rules.Input{
	Item:    "flag:new_refund_flow",
	Version: "c77e01d",          // the version the asking assistant sees
	Owner:   "node:alice",       // from discovery
	Now:     now,                // passed in, never read inside
	Claims:  log.ForItem("flag:new_refund_flow"),
	Params:  rules.Params{K: 1}, // zero value is fine
})
res.Decision // use | hold | wait
res.Used     // ids of the claims that counted (→ decision record's claims_used)
res.Reason   // e.g. "not_ready from owner_chat:alice blocks"
```

`Params`:
- `K`: independent `ready` votes needed for `use` (default 1).
- `OwnerSaidIsOwner`: whether R5 counts `owner_said` claims as the owner's side (an open question, so it's a switch).

## The five rules

Every rule builds a list of **votes**, then counts them. The rules differ in how votes are built:

| Rule | One vote per | Then |
|---|---|---|
| R1 simple majority | unexpired claim | more ready → use, more not_ready → hold, tie → wait |
| R2 not-ready blocks | unexpired claim | any not_ready → hold; ≥ K ready → use; else wait |
| R3 newest only | source (maker node): its newest claim | like R2 |
| R4 copies count once | evidence group | like R2 |
| R5 owner's side required | evidence group | like R2, but wait unless the owner's side says ready |

**Not-ready is always checked first** (R2–R5). That order is what makes the safety property hold.

### How votes are built

**R1/R2: every unexpired claim.** Three claims from one person count three times, and claims about old versions still count. That naivety is what R3–R5 fix.

**R3: newest per source.** For each maker, take the claim with the highest counter in the maker's own clock entry (`claim.Seq()`). *Then* check it: if it's expired or about a different version than the asker sees, it counts as `unknown`. Picking before checking means an expired newest claim never brings back the older claim it superseded.

**R4/R5: evidence groups.** Claims that rest on the same evidence count once:

| Claim rests on | Group | Meaning |
|---|---|---|
| `code`, `tests`, `ticket` | `visible` | everyone who read the same repo is one vote |
| `owner_chat` | `owner_chat:<maker>` | one group per person |
| `owner_said` | `owner_said:<maker>` | one group per person who was told |
| `claim` (a relay) | its original's group | a relay is never a second vote |

A group votes `not_ready` if any member does, else `ready` if any member does.

**Owner's side (R5):** an `owner_chat` claim made by the owner's node, or an `owner_said` claim if `OwnerSaidIsOwner` is set. A relay of the owner's claim is never the owner's side by itself.

## Example: copies outvote the owner

Scenario 05: Nina (owner) says not ready; Paul's and Quinn's assistants read the code and say ready.

| Rule | Votes | Decision |
|---|---|---|
| R1 | ready ×2 (paul, quinn) vs not_ready ×1 (nina) | **use** ✗ |
| R2, R3 | not_ready from nina | hold |
| R4, R5 | groups `visible` (ready), `owner_chat:nina` (not_ready) | hold |

All worked examples are the `examples` table in [`rules_test.go`](rules_test.go):

| Case | Truth | R1 | R2 | R3 | R4 | R5 |
|---|---|---|---|---|---|---|
| Two code copies vs the owner (05) | not ready | use ✗ | hold | hold | hold | hold |
| Everything says ready (02) | ready | use | use | use | use | use |
| Owner's claim is about an old version (03) | ready | wait | hold ✗ | use | use | wait |
| Owner changed their mind | ready | wait | hold ✗ | use | use | use |
| Owner said nothing, code looks fine | not ready | use ✗ | use ✗ | use ✗ | use ✗ | wait |
| Owner's not_ready expired while away | not ready | use ✗ | use ✗ | use ✗ | use ✗ | wait |
| Expired newest claim, older one said ready | not ready | use ✗ | use ✗ | wait | wait | wait |
| A teammate knows the newer status (04) | not ready | wait | hold | hold | hold | hold |
| A relayed claim, K=2 | ready | use | use | use | wait | wait |

✗ = wrong. The expired-claim row is the main finding so far: if the owner's not_ready lapses during their absence, R2–R4 go ahead. That makes the claim lifetime (`claim_ttl`) a safety question.

## Safety property

> With R2–R5, once the owner's newest claim is a current `not_ready` (unexpired, about the asker's version), the decision is never `use`.

`safety_test.go` checks this on 60,000 random claim sets (fixed seed, so any failure is reproducible) for R2–R5, with K ∈ {1, 2, 3} and both owner's-side settings. R1 violates it on the same sets, which shows the random sets aren't trivially safe. `TestDeterministic` checks that shuffling the input claims never changes a result.

## Known limitation: stale relays

If Carol relays Alice's **older** not_ready, and Alice later says ready, Carol's relay is still Carol's newest claim. It joins Alice's group and turns it not_ready, so R3–R5 hold although the owner's latest word is ready. This is safe, but a wrong hold.

The fix (drop a relay whose original is superseded) is an open question in `docs/decisions.md`. `TestStaleRelayHolds` pins the current behavior until the group decides.

## Files

| File | Contents |
|---|---|
| `rules.go` | Types, R1–R5, vote building (`unexpired`, `newestCurrent`, `grouped`, `groupKey`) |
| `rules_test.go` | Worked examples, K, owner's side, other items, empty input, stale relay |
| `safety_test.go` | Random-claim safety property and determinism |
