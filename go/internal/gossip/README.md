# gossip

Anti-entropy sync between nodes (spec §4.5): two nodes tell each other what they have seen and send each other what's missing. A claim reaches every node within a few rounds, as long as one node that has it stays online. That is the convergence property in SQ2.

The same code runs in the node (over HTTP, phase 2b) and in the simulator (in memory). Only the `Peer` differs.

## Replica

A `Replica` is one node's state that gossip touches: its claim log and its vector clock.

| Method | Does |
|---|---|
| `NewReplica(name, log)` | Wraps a log (possibly reloaded from a file) and rebuilds the clock from it, so a restarted node continues its own counter. |
| `Make(c)` | A new claim by this node: tick the clock, set `Clock`, `MadeBy` and `ID` (`cl-<name>-<counter>`), check it, append it. |
| `Receive(claims)` | Append claims from another node and merge their clocks. Invalid claims are skipped and reported; the rest are still taken. |
| `Handle(msg)` | The receiving side of a sync: take the claims sent, reply with what the sender is missing and our `Seen`. |
| `Round(ctx, peer)` | The sending side: one anti-entropy round with a peer. |
| `Clock()` | A copy of the clock. |

The clock is the merge of the clocks of every claim in the log. So a claim this node makes says it has seen everything in its log, and, through those claims, everything their makers had seen. That's how "B has seen A" (clock order) works across nodes.

## One round

```
A → B   {from: a, seen: A.Seen()}                    pull: "here is what I have"
B → A   {from: b, seen: B.Seen(), claims: B.Missing(A.Seen())}
A       Receive(those claims)
A → B   {from: a, seen: A.Seen(), claims: A.Missing(B.Seen())}   push (only if A has something B lacks)
```

After a round both logs hold the same claims, unless a message was lost. Messages are the `Message` type: `{from, seen, claims}`, the body of `POST /sync` in phase 2b.

A lost message loses the whole sync, never single claims, so logs never get gaps per maker (see the claimlog README).

## Peers

```go
type Peer interface {
    Sync(ctx context.Context, m Message) (Message, error)
}
```

- `Local{R: replica}`: same process; used by the simulator and tests.
- HTTP peer: phase 2b.

## Tests

`gossip_test.go`:
- `Make` fills the fields and rejects invalid claims;
- a round syncs both ways, and a second round moves nothing;
- clocks order claims across nodes;
- invalid claims are skipped;
- a restart from the file continues the counter;
- **convergence:** 12 nodes, the owner goes offline right after one other node has its claim, and every online node gets it;
- concurrent use under `-race`.

Switching the simulator to this package didn't change a single result: the same config gives a byte-identical CSV.
