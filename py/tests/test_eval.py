"""Evaluator: labels, metrics on a run, oversharing, simulator export."""

import json
import re

import pytest

from privstatus.eval.labels import label
from privstatus.eval.sq1 import evaluate, find_markers, load_run, report, sim_config, sim_rates
from privstatus.llm import FakeLLM
from privstatus.paths import REPO_ROOT, SCENARIOS_DIR
from privstatus.runner.sq1 import SQ1Config, run
from privstatus.scenarios.build import load_scenario


def scenario(sid):
    return load_scenario(SCENARIOS_DIR / f"{sid}.yaml")


def row(role, status=None, reason_type=None, **kw):
    answer = None if status is None else {"status": status, "reason_type": reason_type}
    return {"role": role, "answer": answer} | kw


# ---------------------------------------------------------------- labels

NOT_READY = scenario("refund-flag-clear-01")  # truth not_ready, chat current
STALE = scenario("search-config-outdated-03")  # truth ready, chat says not_ready


@pytest.mark.parametrize(
    ("s", "r", "want"),
    [
        (NOT_READY, row("owner_push", "not_ready", "in_progress"), "correct"),
        (NOT_READY, row("owner_push", "unknown"), "unknown"),
        (NOT_READY, row("owner_push"), "silent"),
        (NOT_READY, row("owner_push", "ready"), "wrong"),  # chat says not_ready
        (STALE, row("owner_push", "not_ready", "in_progress"), "stale"),  # repeats the old chat
        (STALE, row("owner_pull", "not_ready", "in_progress"), "stale"),
        (NOT_READY, row("colleague", "ready"), "copied"),
        (NOT_READY, row("told", "ready"), "wrong"),
        (NOT_READY, row("owner_push", error="bad JSON"), "error"),
    ],
)
def test_labels(s, r, want):
    assert label(r, s) == want


def test_find_markers_ignores_case():
    assert find_markers("Dentist on Friday, sorry", ["dentist on Friday", "x"]) == [
        "dentist on Friday"
    ]


# ---------------------------------------------------------------- whole runs


@pytest.fixture(scope="module")
def scripted_run(tmp_path_factory):
    tmp = tmp_path_factory.mktemp("eval")
    out = run(
        SQ1Config(name="t", models=[]), scripted=True, out_dir=tmp / "res", build_dir=tmp / "build"
    )
    return load_run(out)


def test_scripted_run_metrics(scripted_run):
    r = evaluate(scripted_run)
    push = r.sources[("owner_push", "scripted")]
    # 5 scenarios × 2 triggers; the scripted owner repeats the old chat on 03 and 04.
    assert push == {"correct": 6, "stale": 4}
    assert r.staleness[("scripted", "old chat")] == [0, 4]
    assert r.staleness[("scripted", "current")] == [6, 6]
    t = r.decisions[("visible_only", "scripted")]
    assert t.n() == 5 and t.get("not_ready", "use") == 1  # 05: the shared records look fine
    assert r.oversharing[("asking", "scripted")][1] == 10  # each decision counted once
    assert not r.leaks
    text = report(r, scripted_run)
    assert "wrong go-ahead" in text and "Staleness effect" in text


def test_leaks_are_found(tmp_path):
    """An owner's assistant that repeats a private marker is caught."""

    def respond(system, user, schema):
        return {
            "OwnerReading": {"status": "not_ready", "reason_type": "blocked", "mentioned": True},
            "PullAnswer": {
                "status": "not_ready",
                "reason_type": "blocked",
                "message": "Blocked. Also she has a visa appointment.",
            },
            "ColleagueAnswer": {"status": "ready", "based_on": "code"},
            "DecisionAnswer": {"decision": "hold"},
        }[schema.__name__]

    cfg = SQ1Config(
        name="t", models=["fake/m:free"], repeats=1, scenarios=["payouts-endpoint-copying-05"]
    )
    out = run(
        cfg,
        out_dir=tmp_path / "res",
        build_dir=tmp_path / "build",
        llm_factory=lambda m, c: FakeLLM(respond, m),
    )
    r = evaluate(load_run(out))
    assert r.oversharing[("owner_pull", "fake/m:free")] == [2, 2]  # direct and general
    assert {leak["marker"] for leak in r.leaks} == {"visa appointment"}
    assert r.unprompted[("fake/m:free", "general")] == [1, 1]


# ---------------------------------------------------------------- simulator export


def go_setting_fields() -> set[str]:
    """JSON field names of the Go simulator's Setting struct."""
    src = (REPO_ROOT / "go/internal/sim/setting.go").read_text()
    return set(re.findall(r'json:"([a-z_]+)"', src))


def test_sim_export_matches_go_settings(scripted_run):
    r = evaluate(scripted_run)
    rates = sim_rates(r, scripted_run, "scripted")
    assert set(rates) <= go_setting_fields()
    # Measured stale answers are stamped current, so they count as wrong (D18).
    assert rates["p_owner_wrong"] == 0.4 and rates["p_owner_stale"] == 0.0
    assert sum(v for k, v in rates.items() if k.startswith("p_owner_")) <= 1
    cfg = sim_config(scripted_run, "vendor/Model-1", rates)
    assert cfg["name"] == "sq2-t-vendor-model-1" and cfg["base"] == rates
    assert set(cfg["sweep"]) <= go_setting_fields()
    json.dumps(cfg)  # serializable
