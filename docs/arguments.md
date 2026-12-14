# Safety and convergence arguments

Short written arguments for the two protocol properties in the spec (§1, SQ2). They refer to the code as it is: rules in `go/internal/rules` (semantics in D11), gossip in `go/internal/gossip`, the claim log in `go/internal/claimlog`. Draft for the paper's method section; needs group review.

Words follow the glossary. "The owner's node" is `node:<owner>`; "the asker" is the asking assistant's node.

---

## 1. Safety

> **Property (S).** With rule R2, R3, R4 or R5 (any K ≥ 1, either owner's-side setting): if the asker's log holds the owner's newest claim on an item, and that claim says `not_ready`, is based on `owner_chat`, is unexpired at decision time, and is about the version the asker sees, then the decision is not `use`.

"Newest" means the highest counter in the owner's own clock entry (`claim.Seq()`).

### Assumptions

- **A1. Honest makers.** Only the owner's node makes claims as `node:<owner>`, and it numbers them with a strictly increasing own counter (`gossip.Replica.Make` ticks its clock entry for every claim). Claims aren't forged or edited. Signatures are a stretch goal; without them, (S) holds only against faulty nodes, not malicious ones.
- **A2. Append-only logs.** A claim in a log stays there (`claimlog`: never edited or deleted, kept in the file across restarts). So once it has arrived, it's still there at decision time.
- **A3.** The rule gets the asker's whole log for the item (`/decide` passes `log.ForItem(item)`).

(S) doesn't depend on discovery: which node is believed to be the owner only matters for R5's `use` condition, never for blocking.

### Argument

All four rules check "any counted `not_ready` vote → `hold`" **before** anything that can lead to `use` (D11, point 7; `block()` and `R5()` in `rules.go`). So it's enough to show that the owner's newest claim `c` is counted as a `not_ready` vote:

- **R2** counts every unexpired claim about the item (`unexpired()`). `c` is unexpired, so it is a `not_ready` vote.
- **R3** keeps one vote per maker: the claim with the highest own counter (`newestCurrent()`). By A1, no other claim from the owner's node has a higher counter, so the owner's vote is `c`. That vote is turned into `unknown` only if the claim is expired or about another version, and `c` is neither. So it stays `not_ready`.
- **R4, R5** take R3's votes, drop the `unknown` ones, and merge the rest into evidence groups (`grouped()`). The owner's `not_ready` vote joins the group `owner_chat:<owner>`. A group's status becomes `not_ready` as soon as one member is `not_ready`, and is never set back to `ready`. So that group votes `not_ready`.

In each case there's at least one counted `not_ready` vote, so the decision is `hold`. ∎

### Checks

- `TestSafetyProperty` (`rules/safety_test.go`): 60,000 random claim sets with a fixed seed. For every set that meets the precondition, R2–R5 never decide `use` for K ∈ {1, 2, 3} and both owner's-side settings. R1 does in the same sets, so the sets aren't trivially safe.
- **Over real nodes:** `TestDecideSpecExample` (`node/node_test.go`) and `make demo`.

### What (S) does not cover

These are the cases where wrong go-aheads still happen. They are what SQ1 and SQ2 measure:

| Case | What happens | Who guards against it |
|---|---|---|
| The owner's assistant never wrote `not_ready` (silent, unknown, wrong) | No blocking claim exists | Nobody: an SQ1 error rate. R5 at least waits when the owner's side isn't `ready` |
| The owner's `not_ready` **expired** during the absence | R2–R4 can go ahead on others' `ready` claims | Only R5 (it waits). So `claim_ttl` is a safety parameter (D11, D13) |
| The owner's claim is about **another version** | Counts as `unknown` for R3+ | R5 waits; R3–R4 may go ahead |
| The claim **hasn't arrived** yet | Not in the log | Convergence (section 2); the time window is the convergence time |
| A **stale but current-looking** owner claim (old chat, new version stamp) | A wrong claim. It is safe if it says `not_ready`, a wrong go-ahead if it says `ready` | Nobody: an SQ1 error rate (D18) |
| **R1** | Majority vote; copies outvote the owner | Not safe by design (baseline) |

(S) is about blocking. It says nothing about availability: R2 also holds on an older `not_ready` from a source whose newest claim is `ready`, which is a wrong hold. R3 and above fix that by counting newest-per-source only.

---

## 2. Convergence

> **Property (C).** Take a set O of online nodes that stays online and can reach each other, and a claim `c` held by at least one node in O. If every node in O keeps running anti-entropy rounds with peers chosen at random (each peer in O chosen with probability at least q > 0), and a round's messages get through with probability at least 1 − p (p < 1), then with probability 1 every node in O eventually holds `c`.

### Assumptions

- **B1.** A1 and A2 above (honest makers, append-only logs).
- **B2. Whole messages.** A sync message is delivered whole or not at all: one HTTP body, or one in-memory call in the simulator. The fault switch drops whole messages (`faults.Drop`). Claims are never lost one by one inside a message.
- **B3.** Rounds are independent: a round fails with probability at most p, whatever happened before.

### Argument

**Step 1: no gaps per maker (invariant).** Every log holds each maker's claims without gaps: if it holds a maker's claim with counter n, it holds counters 1..n as well.
- It holds for an empty log.
- `Make` appends the maker's next counter to its own log.
- In a round, the receiver of `Missing(seen)` gets *every* claim the sender holds whose counter is above the receiver's `seen` for that maker (`claimlog.Missing`). Together with the receiver's gap-free 1..seen, that leaves no gap.
- By B2, either the whole batch arrives or nothing does.
- `Receive` skips only invalid claims, and by B1 there are none.

So the invariant holds after every step.

**Step 2: one round gives both sides the union.** In a completed `Round(A, B)`: A sends `Seen_A`; B answers with `Missing(Seen_A)`, which by step 1 is exactly what A lacks; A appends it; A then sends `Missing(Seen_B)`, exactly what B lacks. Afterwards both hold every claim either held before. If the reply is lost, B may still have taken A's claims, and nothing is lost on either side.

**Step 3: claims never disappear.** By A2 (append-only, saved to the file), a node that holds `c` keeps it, including across a restart.

**Step 4: spread.** Let I be the nodes in O that hold `c` (|I| ≥ 1). While some node u in O lacks `c`, in every period u picks a peer in I with probability at least q·|I| ≥ q, and the round completes with probability at least 1 − p. By step 2 u then holds `c`, and by step 3 it keeps it. So each period, every uninformed node becomes informed with probability at least q(1 − p) > 0, independently of the past (B3). The time until all of O holds `c` is bounded by a sum of geometric waiting times, so it is finite with probability 1. ∎

**How fast.** For push-pull gossip with uniform peer choice, the number of rounds to reach all n nodes grows like log n (Demers et al. 1987, *Epidemic algorithms for replicated database maintenance*; Karp et al. 2000, *Randomized rumor spreading*). We don't prove the bound. We measure it instead: see below.

### What (C) does not cover

- **No online holder.** If every node holding `c` goes offline before a round completes, `c` doesn't spread until one comes back. The typical case is the owner's node (D9) going offline right after its handoff claim. The simulator shows it directly (below).
- **Partitions.** If O splits into groups with no peers across, each group converges on its own.
- **Peers outside O.** A node that picks an offline peer wastes the round, so q shrinks with the share of peers that are offline.
- **Forged or invalid claims** (B1). `Receive` skips them, and a skipped claim followed by a valid one from the same maker would make a gap that `Missing` never repairs. Detecting gaps is future work, together with signatures.

### Measured

`owner_claim_converged_h` in the simulator: hours (one round per node per hour) from the owner's last claim until every online node holds it. `make sim EXP=sq2-convergence`, 2,000 trials per setting:

| Nodes | Median rounds (no loss) | p90 | Median (30% loss) | p90 | Never (30% loss) |
|---|---|---|---|---|---|
| 2 | 0 | 0 | 0 | 0 | 6.5% |
| 4 | 0 | 1 | 1 | 2 | 9.5% |
| 8 | 1 | 2 | 2 | 4 | 11.5% |
| 16 | 2 | 3 | 3 | 5 | 10.7% |
| 32 | 3 | 4 | 5 | 6 | 10.3% |
| 64 | 3 | 4 | 6 | 7 | 9.7% |

- **Growth is slow, consistent with log n.** In the simulator, nodes sync one after another within an hour, so a claim can travel several hops in one "round". These numbers are a lower bound on true synchronous rounds.
- **"Never" is the no-online-holder case.** With 70% handoffs, the owner's last claim is usually written in its last online hour. If that hour's syncs are lost, the claim never leaves before the node goes offline. Without message loss it never happens. The fix is protocol-level: send the handoff earlier, or wait until a peer confirms it before going offline.
- **Real nodes:** in `make demo` (Docker, gossip every 300 ms, 2–4 nodes) the owner's claim reaches the asker in about 0.1 s.
