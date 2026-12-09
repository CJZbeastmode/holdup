# claimlog

A node's memory: an **append-only** list of every claim it has made or received.

- Claims are only ever added. Nothing is edited or deleted; a newer claim supersedes an older one only when the rules read the log.
- The log doesn't decide what counts. Expiry, newest-per-source, versions and evidence groups are the job of [`rules`](../rules/).
- Safe for concurrent use (HTTP API, gossip and decisions run at the same time in a node).
- In memory only for now. Persistence to one append-only file comes in phase 2.

## API

| Method | Does |
|---|---|
| `New()` | Empty log. Returns `*Log`: one shared log per node. |
| `Append(c)` | Adds `c` unless a claim with the same ID is already there. Returns whether it was added. |
| `Len()`, `Has(id)` | Size, and whether a claim is present. |
| `All()` | Every claim, in arrival order (a copy). |
| `ForItem(item)` | Every claim about one work item: what the rules get as input. |
| `Seen()` | Per maker, the highest `Seq` of that maker's claims in this log. |
| `Missing(peer)` | The claims a peer with `Seen() == peer` doesn't have yet. |

`Append` is **idempotent**: appending the same claim twice is the same as once. Gossip relies on this, because the same claim often arrives from several peers.

`Append` copies the claim's clock and `derived_from`, and `All`, `ForItem` and `Seen` return copies. Callers can't change what's stored, and readers never share memory with a writer.

## How gossip uses it

`Seen` and `Missing` make one anti-entropy round:

```
A → B:  A.Seen()               "I have alice up to 2, carol up to 1"
B → A:  B.Missing(A.Seen())    every claim B holds with a maker counter above A's
A:      Append each of them
… and the same from B to A.
```

### Example

```go
a := claimlog.New()
a.Append(alice1) // made by alice, clock {alice: 1}

b := claimlog.New()
b.Append(alice1)
b.Append(alice2) // {alice: 2}
b.Append(bob1)   // {bob: 1}

a.Seen()             // {alice: 1}
b.Missing(a.Seen())  // [alice2, bob1]: 2 > 1 for alice, 1 > 0 for bob
```

After A appends those two claims (and B gets A's missing ones), both logs hold the same claims.

## Two things to know

**`Seen` counts only each maker's own claims.** A claim's clock says what its *maker* had seen, not what *this log* holds. A log holding only Carol's claim `{alice: 2, carol: 1}` has `Seen() == {carol: 1}`, so a peer will still send Alice's claims. Merging whole claim clocks here was a bug; `TestSeenCountsOnlyMakersOwnClaims` guards against it.

**No gaps per maker.** `Missing` assumes that if a log has Alice's claim 3, it also has 1 and 2. A full sync (all of `Missing` delivered) keeps this true. If the simulator drops *single claims inside* a sync, a node can end up with 3 but not 2, and `Missing` will never resend 2. Drop whole syncs, or add gap repair before modelling per-claim drops.
