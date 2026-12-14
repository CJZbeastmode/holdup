# node

One person's status node: the HTTP API from spec §8.4 on top of the claim log, gossip, discovery, the rules and the fault switches. The same program is the central status board with `--board`. API draft: [`docs/api/openapi.yaml`](../../../docs/api/openapi.yaml). Design choices: D17.

```sh
cd go && go run ./cmd/node --name alice --addr :8080 --peers http://localhost:8081 --repo ../build/x/visible/repo
cd go && go run ./cmd/node --name board --board --addr :8090
```

| Flag | Default | Meaning |
|---|---|---|
| `--name` | (required) | node name; the node id is `node:<name>` |
| `--addr` | `:8080` | listen address |
| `--data` | `data/<name>.jsonl` | claim log file (reloaded on start) |
| `--peers` | | comma-separated peer base URLs |
| `--repo` | | repo checkout, for discovery |
| `--gossip-every` | `2s` | time between gossip rounds |
| `--claim-ttl` | `168h` | lifetime of claims this node makes |
| `--assistant-url` | | owner's assistant hook for `POST /ask` |
| `--board` | false | run as the central status board |
| `--seed` | 1 | peer choice and dropped messages |

## Endpoints

| Endpoint | Does |
|---|---|
| `GET /health` | name, mode, offline flag, claim count |
| `GET /owners?item=` | owner candidates from discovery |
| `POST /claims` | **push**: the assistant's answer → a claim made by this node |
| `GET /claims?item=[&all=true]` | unexpired claims (or all) |
| `POST /ask` | **pull**: forward the question to the owner's assistant, record the answer as a pull claim |
| `POST /sync` | gossip: `{from, seen, claims}` both ways (`gossip.Message`) |
| `POST /decide` | run R1–R5 (board: read the owner's entry) |
| `GET/POST /admin/faults` | `{offline, drop_rate, delay_ms}` (test only) |

**The node fills in the claim.** `POST /claims` takes only what the assistant says: item, version, status, reason type, reason, `based_on`, trigger. The node sets id, clock, maker and times, and applies D10's write-only-on-change rule: an unchanged status gives `200` with `written: false` and the standing claim, while renewals (`before_expiry`) always write.

**Offline (D9).** With `offline: true` the node answers `503` to everything but `/health` and `/admin/*` and stops gossiping. So a pull to an offline owner fails, which is the point.

**Pull hook.** `POST /ask` calls `POST {assistant-url}/ask` with `{node, item, version, question}`, expects `{status, reason_type?, reason?, message?}`, and records it as `published: pull`, `trigger: asked`.

## Discovery

[`internal/discovery`](../discovery/), in this order:
1. `OWNERS` file in the repo root: `<item> <person>`
2. the repo: first author of a commit that added the item's name (`git log --all -S<name>`)
3. claims: nodes that wrote `owner_chat` claims about the item. Only an owner's node writes those, so that stands in for the spec's "I own these items" announcements.

Every candidate is returned. `/decide` uses the first one unless the request names an owner.

## Board (`--board`)

- No gossip (`/sync` gives `404`).
- Writes need `by`, and the entry is made by `node:<by>`.
- `/decide` reads the owner's newest entry ([`board.go`](board.go)):
  - ready about this version → `use`;
  - not_ready → `hold`;
  - unknown, another version, expired, or no entry → `wait`.

Its two faults: an owner who forgot (no entry or an old one, simulated by the runner) and a board that's down (`offline`).

## Tests

`node_test.go` (real HTTP with `httptest`, fake clock):
- claim fields, write-only-on-change, bad requests (including unknown fields, so no chat text), expiry;
- gossip node to node, and the gossip loop converging on 4 nodes;
- offline and dropped syncs;
- pull through a hook (and failing when offline or without a hook);
- the board;
- **spec §4.10 end to end:** Alice's not_ready reaches Bob through Carol while Alice is offline. R4 holds, and R1 is outvoted by the two code-based copies.
