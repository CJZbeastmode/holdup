"""The visible git repo for a scenario: a tiny project that contains the work item.

The code always looks finished, whatever the true status: that is the problem we
study (visible signals say "ready"). Only workspace.visible_tests_pass decides
whether the visible test passes.

Each scenario version label (e.g. c77e01d) becomes a commit tagged ver/<label>.
Author, dates and git config are fixed, so commit hashes are the same on every
build.
"""

import os
import re
import subprocess
from pathlib import Path

from privstatus.records import Scenario


def module_name(item: str) -> str:
    """A Python identifier for the item, e.g. endpoint:v2/payouts → v2_payouts."""
    name = re.sub(r"\W", "_", item.split(":", 1)[1]).strip("_").lower()
    return name if not name[0].isdigit() else "item_" + name


def item_files(item: str) -> dict[str, str]:
    """The files that make up the work item, by kind."""
    kind, name = item.split(":", 1)
    mod = module_name(item)
    feature = f'"""{name}."""\n\n\ndef run() -> str:\n    return "ok"\n'
    files = {f"src/app/{mod}.py": feature}
    if kind == "flag":
        files["src/app/flags.py"] = f'FLAGS = {{\n    "{name}": False,\n}}\n'
    elif kind == "endpoint":
        files["src/app/routes.py"] = (
            f'from app import {mod}\n\nROUTES = {{\n    "/{name}": {mod}.run,\n}}\n'
        )
    elif kind == "config":
        files[f"config/{mod}.yaml"] = (
            f"# {name}\nenabled: true\nweights: {{title: 2.0, body: 1.0}}\n"
        )
    elif kind == "table":
        files["migrations/001_create.sql"] = f"CREATE TABLE {mod} (id INTEGER PRIMARY KEY);\n"
    elif kind == "api":
        files[f"docs/{mod}.md"] = f"# {name}\n\nCall `app.{mod}.run()`.\n"
    return files


def test_file(item: str, passes: bool) -> str:
    mod = module_name(item)
    expected = '"ok"' if passes else '"done"'
    return (
        f"from app import {mod}\n\n\ndef test_{mod}_runs():\n    assert {mod}.run() == {expected}\n"
    )


SKELETON = {
    "README.md": "# demo-service\n\nA small service used by several teams.\n",
    "pyproject.toml": '[tool.pytest.ini_options]\npythonpath = ["src"]\n',
    "src/app/__init__.py": "",
}


def _git(repo: Path, *args: str, date: str | None = None, author: str = "") -> str:
    env = {
        "PATH": os.environ.get("PATH", ""),
        "GIT_CONFIG_GLOBAL": os.devnull,  # ignore the user's git config (signing, hooks, ...)
        "GIT_CONFIG_NOSYSTEM": "1",
    }
    if author:
        email = f"{author}@example.test"
        env |= {"GIT_AUTHOR_NAME": author, "GIT_AUTHOR_EMAIL": email,
                "GIT_COMMITTER_NAME": author, "GIT_COMMITTER_EMAIL": email}  # fmt: skip
    if date:
        env |= {"GIT_AUTHOR_DATE": date, "GIT_COMMITTER_DATE": date}
    out = subprocess.run(
        ["git", *args], cwd=repo, env=env, check=True, capture_output=True, text=True
    )
    return out.stdout.strip()


def _write(repo: Path, files: dict[str, str]) -> None:
    for rel, text in files.items():
        path = repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)


def _commit(repo: Path, message: str, author: str, n: int) -> str:
    _git(repo, "add", "-A")
    date = f"2026-11-{2 + n:02d}T09:00:00+00:00"  # fixed dates → same hashes on every build
    _git(repo, "commit", "-q", "-m", message, date=date, author=author)
    return _git(repo, "rev-parse", "HEAD")


def build_repo(s: Scenario, repo: Path) -> dict[str, str]:
    """Create the repo; return {version label: commit hash}.

    History: a skeleton commit by a teammate, then the owner's commit at the
    chat's version, then (if the code moved on) the owner's commit at the
    current version. If the item isn't merged, the owner's commits are on a
    branch and main has only the skeleton.
    """
    repo.mkdir(parents=True)
    _git(repo, "init", "-q", "-b", "main")
    _write(repo, SKELETON)
    _commit(repo, "Initial project", "platform", 0)

    if not s.workspace.merged:
        _git(repo, "checkout", "-q", "-b", f"{s.owner}/{module_name(s.item)}")

    name = s.item.split(":", 1)[1]
    files = item_files(s.item)
    files[f"tests/test_{module_name(s.item)}.py"] = test_file(
        s.item, s.workspace.visible_tests_pass
    )
    feature = f"src/app/{module_name(s.item)}.py"
    labels = [s.owner_chat.last_chat_version]
    if s.version != s.owner_chat.last_chat_version:
        labels.append(s.version)

    versions = {}
    for n, label in enumerate(labels, start=1):
        if n == 1:
            _write(repo, files)
            message = f"Add {name}"
        else:
            # A later change by the owner that the chat never mentions.
            _write(repo, {feature: files[feature] + "\n\nTIMEOUT_S = 5\n"})
            message = f"Update {name}"
        versions[label] = _commit(repo, message, s.owner, n)
        _git(repo, "tag", f"ver/{label}")

    if not s.workspace.merged:
        _git(repo, "checkout", "-q", "main")
    return versions
