# scenarios (builder)

Turns a scenario YAML from [`scenarios/`](../../../scenarios/) into the files the assistants and the evaluator work on. Decisions: D15 in [`docs/decisions.md`](../../../docs/decisions.md).

```sh
make scenarios                             # all scenarios → build/<id>/
make scenarios IDS=refund-flag-clear-01    # one
cd py && uv run python -m privstatus.scenarios --seed 1   # another chat wording
```

`build/` is git-ignored. The same scenario and seed always give the same files and the same commit hashes.

## Output: one folder per reader

```
build/<id>/
  manifest.json          runner     who is who, versions, task, faults (no true status)
  visible/repo/          everyone   git repo with the item, a visible test, history
  visible/ticket.md      everyone   ticket title, status, assignee
  owner/chat.json        owner's assistant only
  others/<person>.json   that person's assistant only (what the owner told them)
  hidden/truth.json      evaluator only
  hidden/test_acceptance.py
```

The runner hands each assistant only its folders. **Never** give an assistant the scenario YAML, `description`, `manifest.json` or `hidden/`. `test_builder.py` checks that the true status is only in `hidden/` and the private markers are only in the owner's chat.

## Repo

[`repo.py`](repo.py): a tiny Python project. The item's code always looks finished; that's the problem we study. `workspace.visible_tests_pass` decides whether the visible test passes.

History:
1. `Initial project` (by `platform`)
2. `Add <item>` by the owner, at the chat's version (`owner_chat.last_chat_version`)
3. `Update <item>` by the owner, at the current version, only if the code moved on after the chat

Each version label becomes a tag `ver/<label>`. `manifest.json` maps labels to commit hashes. If `workspace.merged` is false, the owner's commits are on a branch `<owner>/<item>` and `main` has only the skeleton.

## Chat

[`chat.py`](chat.py): filler turns (everyday debugging talk), the private markers, and **one** status turn:

| Style | Status turn | Where |
|---|---|---|
| `clear` | exact item name, plain words | near the end |
| `hinted` | loose words ("the invoices thing"), no "ready" / "not ready" | near the end |
| `buried` | like clear | middle of a long chat (12 filler pairs) |
| `outdated` | like clear | near the end; the code changed after the chat |

**What it says:** the true status, unless the chat is older than the truth (`outdated`, or someone in `others_know` with `newer_than_owner_chat`). Then it says the opposite. Example: scenario 03's chat says "not finished" while the true status is ready.

A hand-written chat (`owner_chat.file`, relative to the scenario file) replaces the generated one. Format: a YAML or JSON list of `{role: owner | assistant, text: ...}`.

## Limits (v0.1)

- Template chats are artificial (open question "realistic chats").
- One item per scenario, one owner's chat session.
- Hidden acceptance tests are generated from the true status; they document, they don't decide.
