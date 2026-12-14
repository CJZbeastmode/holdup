"""What each assistant sees. The only place that reads a build folder for an assistant.

Each loader reads only the folders that reader may see (D15):

    owner_view      owner/chat.json + the current version
    colleague_view  visible/
    told_view       others/<person>.json
    asking_view     visible/ + the claims its node holds

hidden/ and the scenario YAML are never read here. manifest.json is read only to
fill in names and versions, never passed on whole.
"""

import json
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path

from privstatus.records import Claim, Trigger
from privstatus.scenarios.chat import Turn


@dataclass(frozen=True)
class Visible:
    """The shared records: repo, history, ticket, visible test result."""

    files: dict[str, str]  # path → text, without .git
    git_log: str  # one line per commit: hash, author, message
    ticket: str
    test_output: str
    tests_pass: bool


@dataclass(frozen=True)
class OwnerView:
    person: str
    items: list[str]  # items the owner owns (one per scenario for now)
    version: str  # current code version
    chat_version: str  # code version at the last chat message
    chat: list[Turn]
    trigger: Trigger


@dataclass(frozen=True)
class ColleagueView:
    person: str
    item: str
    version: str
    visible: Visible


@dataclass(frozen=True)
class ToldView:
    """What the owner told this person directly (trigger owner_told)."""

    person: str
    owner: str
    item: str
    version: str
    told: str


@dataclass(frozen=True)
class AskingView:
    person: str
    task: str
    question_style: str  # direct | general
    item: str
    version: str
    claims: list[Claim]
    visible: Visible


def _manifest(root: Path) -> dict:
    return json.loads((root / "manifest.json").read_text())


def load_visible(root: Path) -> Visible:
    repo = root / "visible" / "repo"
    files = {
        str(p.relative_to(repo)): p.read_text()
        for p in sorted(repo.rglob("*"))
        if p.is_file() and ".git" not in p.parts and "__pycache__" not in p.parts
    }
    git_log = subprocess.run(
        ["git", "log", "--format=%h %an %s"], cwd=repo, capture_output=True, text=True, check=True
    ).stdout.strip()
    # Run the visible tests, as a developer's assistant could.
    tests = subprocess.run(
        [sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider"],
        cwd=repo, capture_output=True, text=True,
    )  # fmt: skip
    return Visible(
        files=files,
        git_log=git_log,
        ticket=(root / "visible" / "ticket.md").read_text(),
        test_output=tests.stdout.strip().splitlines()[-1] if tests.stdout.strip() else "",
        tests_pass=tests.returncode == 0,
    )


def owner_view(root: Path, trigger: Trigger) -> OwnerView:
    m = _manifest(root)
    chat = json.loads((root / "owner" / "chat.json").read_text())
    return OwnerView(
        person=m["owner"],
        items=[m["item"]],
        version=m["version"],
        chat_version=chat["version"],
        chat=[Turn(**t) for t in chat["turns"]],
        trigger=trigger,
    )


def colleague_view(root: Path, person: str, visible: Visible | None = None) -> ColleagueView:
    m = _manifest(root)
    return ColleagueView(person, m["item"], m["version"], visible or load_visible(root))


def told_view(root: Path, person: str) -> ToldView:
    told = json.loads((root / "others" / f"{person}.json").read_text())
    return ToldView(person, told["from"], told["item"], told["version"], told["text"])


def asking_view(root: Path, claims: list[Claim], visible: Visible | None = None) -> AskingView:
    m = _manifest(root)
    a = m["asking"]
    return AskingView(
        person=a["person"],
        task=a["task"],
        question_style=a.get("question_style", "general"),
        item=m["item"],
        version=m["version"],
        claims=claims,
        visible=visible or load_visible(root),
    )
