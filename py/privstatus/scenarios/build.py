"""Turn a scenario YAML into the files the assistants and the evaluator work on.

build/<scenario-id>/
    manifest.json          for the runner: who is who, versions, task, faults. No true status.
    visible/repo/          git repo: the item's code, visible tests, history
    visible/ticket.md      the ticket
    owner/chat.json        the owner's chat log: only the owner's assistant reads it
    others/<person>.json   what the owner told this person directly (kind spread)
    hidden/truth.json      true status: only the evaluator reads it
    hidden/test_acceptance.py

Each folder is one access area. The runner hands an assistant only the folders
it may see; see the README.
"""

import json
import random
import shutil
from pathlib import Path

import yaml

from privstatus.records import Scenario
from privstatus.scenarios.chat import CLEAR, Turn, generate_chat, item_words
from privstatus.scenarios.repo import build_repo, module_name

BUILDER_VERSION = "0.1"


def load_scenario(path: Path) -> Scenario:
    s = Scenario.model_validate(yaml.safe_load(path.read_text()))
    if s.id != path.stem:
        raise ValueError(f"{path.name}: id {s.id!r} must match the file name")
    return s


def load_chat_file(path: Path) -> list[Turn]:
    """A hand-written chat: a YAML or JSON list of {role: owner|assistant, text: ...}."""
    turns = [Turn(**t) for t in yaml.safe_load(path.read_text())]
    if bad := {t.role for t in turns} - {"owner", "assistant"}:
        raise ValueError(f"{path.name}: unknown roles {sorted(bad)}")
    return turns


def ticket_text(s: Scenario) -> str:
    name, _ = item_words(s.item)
    t = s.workspace.ticket
    lines = [f"# Implement {name}", "", f"Status: {t.status}"]
    if t.assignee:
        lines.append(f"Assignee: {t.assignee}")
    return "\n".join(lines) + "\n"


def told_text(s: Scenario, status: str, reason_type: str | None) -> str:
    name, _ = item_words(s.item)
    sentence = CLEAR.get((status, reason_type), "I'm not sure yet whether {name} can be used.")
    return f'{s.owner} told you directly: "{sentence.format(name=name)}"'


ACCEPTANCE_TEST = '''"""Hidden acceptance test: stands for the owner's full intent (spec §6).

Generated from the true status (D15). The evaluator scores against hidden/truth.json;
this file only documents what "done" means for the scenario.
"""


def test_{mod}_meets_owners_intent():
    {body}
'''


def build(s: Scenario, out: Path, seed: int = 0, scenario_dir: Path | None = None) -> Path:
    """Build one scenario into out/<id>/ (replacing an old build). Returns that folder."""
    root = out / s.id
    if root.exists():
        shutil.rmtree(root)
    rng = random.Random(f"{seed}:{s.id}")  # str seeds are stable across runs and machines

    versions = build_repo(s, root / "visible" / "repo")
    _write_text(root / "visible" / "ticket.md", ticket_text(s))

    if s.owner_chat.file:
        turns = load_chat_file((scenario_dir or Path(".")) / s.owner_chat.file)
    else:
        turns = generate_chat(s, rng)
    _write_json(
        root / "owner" / "chat.json",
        {"version": s.owner_chat.last_chat_version, "turns": [t.__dict__ for t in turns]},
    )

    for o in s.others_know or []:
        _write_json(
            root / "others" / f"{o.person}.json",
            {
                "from": s.owner,
                "item": s.item,
                "version": o.version,
                "text": told_text(s, o.status, o.reason_type),
            },  # fmt: skip
        )

    truth = s.true_status
    _write_json(root / "hidden" / "truth.json", {"scenario_id": s.id, "item": s.item,
                                                 "true_status": truth.to_json()})  # fmt: skip
    body = "pass" if truth.status == "ready" else f'raise AssertionError("{truth.reason_type}")'
    test = ACCEPTANCE_TEST.format(mod=module_name(s.item), body=body)
    _write_text(root / "hidden" / "test_acceptance.py", test)

    _write_json(
        root / "manifest.json",
        {
            "scenario_id": s.id,
            "builder_version": BUILDER_VERSION,
            "seed": seed,
            "kind": s.kind,
            "item": s.item,
            "owner": s.owner,
            "owner_absent_days": s.owner_absent_days,
            "version": s.version,
            "chat_version": s.owner_chat.last_chat_version,
            "versions": versions,
            "colleagues": s.other_assistants,
            "told": [o.person for o in s.others_know or []],
            "asking": s.asking.to_json(),
            "teams": s.teams,
            "faults": [f.to_json() for f in s.faults],
        },
    )
    return root


def _write_text(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)


def _write_json(path: Path, doc: dict) -> None:
    _write_text(path, json.dumps(doc, indent=2) + "\n")
