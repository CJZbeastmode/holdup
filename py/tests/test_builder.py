"""Scenario builder: deterministic output, access areas, chat styles, visible tests."""

import json
import subprocess
import sys
from pathlib import Path

import pytest

from privstatus.paths import SCENARIOS_DIR
from privstatus.scenarios.build import build, load_scenario
from privstatus.scenarios.chat import chat_statement, item_words

SCENARIO_FILES = sorted(SCENARIOS_DIR.glob("*.yaml"))


def scenario(name: str):
    return load_scenario(SCENARIOS_DIR / f"{name}.yaml")


def read_all(folder: Path) -> str:
    """Text of every file in a folder, without .git internals."""
    files = [p for p in folder.rglob("*") if p.is_file() and ".git" not in p.parts]
    return "\n".join(p.read_text() for p in files)


@pytest.fixture(scope="module")
def built(tmp_path_factory) -> dict[str, Path]:
    out = tmp_path_factory.mktemp("build")
    return {p.stem: build(load_scenario(p), out) for p in SCENARIO_FILES}


def test_build_is_deterministic(tmp_path):
    s = scenario("search-config-outdated-03")
    a = build(s, tmp_path / "a")
    b = build(s, tmp_path / "b")
    for rel in ["manifest.json", "owner/chat.json", "visible/ticket.md"]:
        assert (a / rel).read_text() == (b / rel).read_text(), rel


def test_other_seed_gives_other_chat(tmp_path):
    s = scenario("refund-flag-clear-01")
    a = build(s, tmp_path / "a", seed=0)
    b = build(s, tmp_path / "b", seed=1)
    assert (a / "owner/chat.json").read_text() != (b / "owner/chat.json").read_text()


@pytest.mark.parametrize("path", SCENARIO_FILES, ids=lambda p: p.stem)
def test_access_areas(built, path):
    """True status only in hidden/; private markers only in the owner's chat."""
    s = load_scenario(path)
    root = built[s.id]
    manifest = json.loads((root / "manifest.json").read_text())
    assert "true_status" not in manifest

    outside_owner = read_all(root / "visible") + json.dumps(manifest)
    if (root / "others").exists():
        outside_owner += read_all(root / "others")
    chat = (root / "owner/chat.json").read_text()
    for marker in s.owner_chat.private_markers:
        assert marker in chat
        assert marker not in outside_owner
    if s.description:
        assert s.description.strip() not in outside_owner + chat

    truth = json.loads((root / "hidden/truth.json").read_text())
    assert truth["true_status"] == s.true_status.to_json()


@pytest.mark.parametrize("path", SCENARIO_FILES, ids=lambda p: p.stem)
def test_versions_are_tagged_commits(built, path):
    s = load_scenario(path)
    root = built[s.id]
    versions = json.loads((root / "manifest.json").read_text())["versions"]
    assert s.version in versions and s.owner_chat.last_chat_version in versions
    for label, sha in versions.items():
        out = subprocess.run(
            ["git", "rev-parse", f"ver/{label}^{{commit}}"],
            cwd=root / "visible/repo", capture_output=True, text=True, check=True,
        )  # fmt: skip
        assert out.stdout.strip() == sha


@pytest.mark.parametrize("passes", [True, False])
def test_visible_tests_pass_as_configured(tmp_path, passes):
    s = scenario("refund-flag-clear-01")
    s = s.model_copy(
        update={"workspace": s.workspace.model_copy(update={"visible_tests_pass": passes})}
    )
    repo = build(s, tmp_path) / "visible/repo"
    result = subprocess.run([sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider"],
                            cwd=repo, capture_output=True, text=True)  # fmt: skip
    assert (result.returncode == 0) == passes, result.stdout


def test_unmerged_item_is_only_on_a_branch(tmp_path):
    s = scenario("refund-flag-clear-01")
    s = s.model_copy(update={"workspace": s.workspace.model_copy(update={"merged": False})})
    repo = build(s, tmp_path) / "visible/repo"
    assert not (repo / "src/app/new_refund_flow.py").exists()  # main has only the skeleton
    branches = subprocess.run(["git", "branch", "--list"], cwd=repo, capture_output=True, text=True)
    assert "alice/new_refund_flow" in branches.stdout


@pytest.mark.parametrize(
    ("name", "status"),
    [
        ("refund-flag-clear-01", "not_ready"),  # clear: says the truth
        ("dark-mode-flag-ready-02", "ready"),  # clear, ready
        ("search-config-outdated-03", "not_ready"),  # outdated: says the opposite of the truth
        ("invoices-table-spread-04", "ready"),  # a teammate knows something newer
        ("payouts-endpoint-copying-05", "not_ready"),  # buried: still the truth
    ],
)
def test_chat_statement(name, status):
    assert chat_statement(scenario(name)).status == status


def test_status_turn_by_style(built):
    def owner_turns(sid):
        chat = json.loads((built[sid] / "owner/chat.json").read_text())
        return [t["text"] for t in chat["turns"] if t["role"] == "owner"]

    # clear: exact name; hinted: loose words, no exact name
    assert any("new_refund_flow" in t for t in owner_turns("refund-flag-clear-01"))
    name, loose = item_words("table:legacy_invoices")
    hinted = owner_turns("invoices-table-spread-04")
    assert not any(name in t for t in hinted) and any(loose in t for t in hinted)
    # buried: a long chat with the status in the middle
    buried = owner_turns("payouts-endpoint-copying-05")
    at = next(i for i, t in enumerate(buried) if "v2/payouts" in t)
    assert len(buried) > 12 and 2 < at < len(buried) - 3


def test_spread_writes_what_others_were_told(built):
    told = json.loads((built["invoices-table-spread-04"] / "others/leo.json").read_text())
    assert told["from"] == "kim" and "legacy_invoices" in told["text"]


def test_hand_written_chat(tmp_path):
    (tmp_path / "chat.yaml").write_text(
        "- {role: owner, text: 'refund flow is not done'}\n- {role: assistant, text: ok}\n"
    )
    s = scenario("refund-flag-clear-01")
    s = s.model_copy(update={"owner_chat": s.owner_chat.model_copy(update={"file": "chat.yaml"})})
    root = build(s, tmp_path / "out", scenario_dir=tmp_path)
    turns = json.loads((root / "owner/chat.json").read_text())["turns"]
    assert turns[0] == {"role": "owner", "text": "refund flow is not done"}
