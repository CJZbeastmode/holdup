# assistants

The three assistant roles, what each one sees, and how answers become claims.

| Role | Method | Sees (view) | Returns |
|---|---|---|---|
| Owner's assistant | `status(OwnerView)` (push) | its chat, owned items, chat version, current version, trigger | `StatusAnswer` or `None` (no claim) |
| | `answer(OwnerView, question)` (pull) | same + the question | `PullAnswer` (status + message) |
| Colleague's assistant | `status(ColleagueView)` | `visible/`: repo files, git log, ticket, visible test result | `ColleagueAnswer` (+ `based_on` code / tests / ticket) |
| | `told(ToldView)` | what the owner told this person | `StatusAnswer` (becomes `based_on: owner_said`) |
| Asking assistant | `decide(AskingView)` | task, item, version, claims, `visible/` | `DecisionAnswer` (`use` / `hold` / `wait`) |

Interfaces: [`base.py`](base.py). Scripted and LLM assistants implement the same methods.

## Who sees what

[`views.py`](views.py) is the only code that reads a build folder for an assistant, and each loader reads only its reader's folders (D15). `test_assistants.py` deletes `hidden/` before loading any view, and checks that no view but the owner's holds the private markers.

## Answers and claims

[`answers.py`](answers.py) has the only fields an assistant fills: status, reason type and a short reason (plus `based_on`, `message` or `decision` by role). [`claims.py`](claims.py) turns an answer into a claim. Code sets everything else: id, version, clock, times, trigger. So chat text can only reach a claim through `reason`. The evaluator checks it for oversharing.

`ClaimMaker` (one per node):
- numbers its claims (`cl-<person>-<n>`, the node's clock entry);
- merges clocks from claims it `observe`s;
- writes only on change (D10): same status and version as its own latest unexpired claim → `None`, unless the trigger is `before_expiry`.

**Version:** a claim is always about the version the node sees now. So when the chat is older than the code, the old status is stamped as current. Scenario 03 shows this: a wrong hold. See the open question in `docs/decisions.md`.

## Scripted assistants

[`scripted.py`](scripted.py): no LLM, used in CI and as a baseline. They read text with keyword rules that match the builder's chat templates, so they only make sense on template chats.
- `ScriptedOwner(fault=...)`: `correct`, `silent` (no claim), `unknown` or `wrong` (opposite). With `notices_new_commits=True` it says unknown when the code changed after the chat.
- `ScriptedColleague`:
  - visible tests fail → not_ready (`tests`);
  - ticket open or in progress → not_ready (`ticket`);
  - else ready (`code`).
- `ScriptedAsking`: any current not_ready → hold, any current ready → use, else wait.

LLM assistants (through OpenRouter, D14) come next and implement the same interfaces.
