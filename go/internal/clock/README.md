# clock

Vector clocks: how a node tells which claim came first **without trusting machine clocks**, since computers' clocks drift.

## The idea

Every claim carries a `VC`: one counter per node. Keys are node names without the `node:` prefix. A missing key means 0.

```go
v := clock.VC{"alice": 7, "carol": 3}
```

This means: the claim was made after its maker had seen Alice's first 7 claims and Carol's first 3.

Two rules keep the counters meaningful:
- When a node **makes** a claim, it adds 1 to its own counter (`Tick`).
- When a node **receives** a claim, it takes the larger of each counter (`Merge`), so its next claim shows it has seen that one.

## Example

```
Alice makes a claim             → {alice: 1}
Alice makes another             → {alice: 2}
Carol receives it, makes one    → {alice: 2, carol: 1}
Dave, who saw nothing, makes one → {dave: 1}
```

Comparing them:

| a | b | `Compare(a, b)` | Why |
|---|---|---|---|
| `{alice: 1}` | `{alice: 2}` | `Before` | b is ahead or equal everywhere, a is behind somewhere |
| `{alice: 2, carol: 1}` | `{alice: 2}` | `After` | Carol's claim has seen Alice's 2nd |
| `{alice: 2, carol: 1}` | `{dave: 1}` | `Concurrent` | each has seen something the other hasn't: a real disagreement |
| `{alice: 2}` | `{alice: 2, carol: 0}` | `Equal` | an explicit 0 is the same as a missing key |

## API

| Function | Does |
|---|---|
| `v.Copy()` | Independent copy of v. |
| `v.Tick(node)` | Copy of v with `node`'s counter + 1. Call when a node makes a claim. |
| `v.Merge(w)` | Element-wise maximum of v and w: a clock that has seen everything either has. |
| `Compare(a, b)` | `Equal`, `Before`, `After` or `Concurrent`. |

None of these change the clock they're called on; they return a new one. Claims are shared between nodes and logs, so changing a clock in place would change every copy of the claim. A Go map variable is a reference, so `Tick` and `Merge` copy first.

## Where it's used

- **`claim.Seq()`** reads the maker's own counter. A higher counter from the same maker means a newer claim; R3–R5 use this to find each source's newest claim.
- **`claimlog`** keeps a `seen` clock: for each maker, the highest `Seq` of that maker's claims it holds. Gossip sends it to a peer to ask for anything newer (`Missing`). It deliberately does *not* merge whole claim clocks: a claim's clock says what its maker had seen, not what this log holds.
- **`Compare`** is not used by the rules yet. Within one source, the counter is enough. It's needed when claims from different sources must be ordered (e.g. detecting concurrent claims in the simulator).
