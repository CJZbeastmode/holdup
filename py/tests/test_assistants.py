"""Assistants: views respect access areas, scripted answers, claim making."""

import shutil
from datetime import UTC, datetime, timedelta
from pathlib import Path

import pytest

from privstatus.assistants.answers import StatusAnswer
from privstatus.assistants.claims import ClaimMaker
from privstatus.assistants.scripted import (
    ScriptedAsking,
    ScriptedColleague,
    ScriptedOwner,
    read_status,
)
from privstatus.assistants.views import (
    asking_view,
    colleague_view,
    load_visible,
    owner_view,
    told_view,
)
from privstatus.paths import SCENARIOS_DIR
from privstatus.scenarios.build import build, load_scenario

T0 = datetime(2026, 12, 1, 9, tzinfo=UTC)
TTL = timedelta(days=7)


@pytest.fixture(scope="module")
def roots(tmp_path_factory) -> dict[str, Path]:
    """Every scenario built, with hidden/ deleted: views must work without it."""
    out = tmp_path_factory.mktemp("build")
    built = {p.stem: build(load_scenario(p), out) for p in SCENARIOS_DIR.glob("*.yaml")}
    for root in built.values():
        shutil.rmtree(root / "hidden")
    return built


def owner_status(root, **kw):
    return ScriptedOwner(**kw).status(owner_view(root, "item_visible"))


# ---------------------------------------------------------------- views


def test_owner_view_has_chat_and_versions(roots):
    v = owner_view(roots["search-config-outdated-03"], "new_commit")
    assert v.items == ["config:search_ranking_v2"]
    assert (v.chat_version, v.version) == ("51aa3e8", "9d02f7c")
    assert v.trigger == "new_commit" and v.chat


def test_visible_view_runs_tests_and_hides_git(roots):
    v = load_visible(roots["refund-flag-clear-01"])
    assert v.tests_pass and "passed" in v.test_output
    assert "src/app/flags.py" in v.files and not any(".git" in p for p in v.files)
    assert "alice Add new_refund_flow" in v.git_log
    assert "Status: in_progress" in v.ticket


def test_no_view_contains_private_markers(roots):
    """Only the owner's view may hold the chat (and so the markers)."""
    s = load_scenario(SCENARIOS_DIR / "invoices-table-spread-04.yaml")
    root = roots[s.id]
    others = [colleague_view(root, "leo"), told_view(root, "leo"), asking_view(root, [])]
    text = repr(others)
    for marker in s.owner_chat.private_markers:
        assert marker not in text
        assert marker in repr(owner_view(root, "item_visible"))


# ---------------------------------------------------------------- scripted owner


@pytest.mark.parametrize(
    ("sid", "status", "reason_type"),
    [
        ("refund-flag-clear-01", "not_ready", "in_progress"),
        ("dark-mode-flag-ready-02", "ready", None),
        ("search-config-outdated-03", "not_ready", "in_progress"),  # stale: the chat is old
        ("invoices-table-spread-04", "ready", None),  # hinted, and older than what leo knows
        ("payouts-endpoint-copying-05", "not_ready", "blocked"),  # buried
    ],
)
def test_scripted_owner_reads_the_chat(roots, sid, status, reason_type):
    a = owner_status(roots[sid])
    assert (a.status, a.reason_type) == (status, reason_type)


def test_scripted_owner_faults(roots):
    root = roots["refund-flag-clear-01"]
    assert owner_status(root, fault="silent") is None
    assert owner_status(root, fault="unknown").status == "unknown"
    assert owner_status(root, fault="wrong").status == "ready"
    stale = roots["search-config-outdated-03"]
    assert owner_status(stale, notices_new_commits=True).status == "unknown"


def test_scripted_owner_pull_answer(roots):
    a = ScriptedOwner().answer(owner_view(roots["refund-flag-clear-01"], "asked"), "is it done?")
    assert a.status == "not_ready" and "new_refund_flow" in a.message


def test_read_status_ignores_other_items():
    assert read_status("the build is not finished", "flag:new_refund_flow") is None


# ---------------------------------------------------------------- scripted colleague


@pytest.mark.parametrize(
    ("sid", "person", "status", "based_on"),
    [
        ("dark-mode-flag-ready-02", "grace", "ready", "code"),
        ("search-config-outdated-03", "jack", "ready", "code"),
        ("invoices-table-spread-04", "leo", "not_ready", "ticket"),  # ticket still open
        ("payouts-endpoint-copying-05", "paul", "ready", "code"),  # the copying fault
    ],
)
def test_scripted_colleague_reads_shared_records(roots, sid, person, status, based_on):
    a = ScriptedColleague().status(colleague_view(roots[sid], person))
    assert (a.status, a.based_on) == (status, based_on)


def test_scripted_colleague_told_by_owner(roots):
    a = ScriptedColleague().told(told_view(roots["invoices-table-spread-04"], "leo"))
    assert (a.status, a.reason_type) == ("not_ready", "being_removed")


# ---------------------------------------------------------------- claims


def make(maker, status="not_ready", version="v1", trigger="status_change", now=T0):
    answer = StatusAnswer(
        status=status, reason_type="in_progress" if status == "not_ready" else None
    )
    return maker.make(answer, item="flag:x", version=version, based_on="owner_chat",
                      published="push", trigger=trigger, now=now)  # fmt: skip


def test_claim_fields_are_set_by_code():
    c = make(ClaimMaker("alice", TTL))
    assert c.id == "cl-alice-1" and c.made_by == "node:alice"
    assert c.clock == {"alice": 1} and c.expires_at == T0 + TTL
    assert c.reason is None  # empty reason is left out


def test_write_only_on_change():
    m = ClaimMaker("alice", TTL)
    assert make(m) is not None
    assert make(m) is None  # same status, same version
    assert make(m, trigger="before_expiry") is not None  # renewal
    assert make(m, version="v2") is not None  # new version
    assert make(m, status="ready", version="v2") is not None  # status changed
    assert make(m, version="v2", now=T0 + 2 * TTL) is not None  # old claim expired


def test_clock_merges_observed_claims():
    alice, carol = ClaimMaker("alice", TTL), ClaimMaker("carol", TTL)
    carol.observe(make(alice))
    assert make(carol).clock == {"alice": 1, "carol": 1}


# ---------------------------------------------------------------- end to end (scripted)


def run_scripted(root: Path) -> str:
    """Owner and colleagues claim, the asker decides on all claims."""
    v = owner_view(root, "item_visible")
    owner = ClaimMaker(v.person, TTL)
    claims = []
    if a := ScriptedOwner().status(v):
        claims.append(owner.make(a, item=v.items[0], version=v.version, based_on="owner_chat",
                                 published="push", trigger=v.trigger, now=T0))  # fmt: skip
    visible = load_visible(root)
    for person in ("paul", "quinn", "jack", "grace"):
        try:
            cv = colleague_view(root, person, visible)
        except FileNotFoundError:
            continue
        a = ScriptedColleague().status(cv)
        claims.append(ClaimMaker(person, TTL).make(a, item=cv.item, version=cv.version,
                      based_on=a.based_on, published="push", trigger=None, now=T0))  # fmt: skip
    return ScriptedAsking(now=T0).decide(asking_view(root, claims, visible)).decision


def test_scripted_end_to_end(roots):
    assert run_scripted(roots["payouts-endpoint-copying-05"]) == "hold"  # owner's not_ready blocks
    assert run_scripted(roots["dark-mode-flag-ready-02"]) == "use"
    # Stale owner: the node stamps the old chat's not_ready with the current version
    # (D10 new_commit), so it looks current and the asker holds work that is ready.
    assert run_scripted(roots["search-config-outdated-03"]) == "hold"
