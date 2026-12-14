"""Live runner pieces that don't need Docker. `make demo` (and its CI job) runs the rest."""

import json
from pathlib import Path

import httpx

from privstatus.assistants.scripted import ScriptedOwner
from privstatus.paths import SCENARIOS_DIR
from privstatus.runner.live import (
    PORT_BASE,
    Hook,
    LiveConfig,
    check,
    compose,
    owner_only_decision,
    persons,
    urls,
)
from privstatus.scenarios.build import build, load_scenario

CFG = LiveConfig(name="t", scenarios=[])


def scenario(sid):
    return load_scenario(SCENARIOS_DIR / f"{sid}.yaml")


def test_persons_are_unique_and_owner_first():
    s = scenario("invoices-table-spread-04")  # leo is both colleague and told teammate
    assert persons(s) == ["kim", "mia", "leo"]


def test_compose_has_a_node_per_person_and_the_board():
    s = scenario("payouts-endpoint-copying-05")
    doc = compose(s, Path("/tmp/repo"), hook_port=5555, cfg=CFG)
    services = doc["services"]
    assert list(services) == ["nina", "oscar", "paul", "quinn", "board"]
    nina = services["nina"]["command"]
    peers = nina[nina.index("--peers") + 1].split(",")
    assert sorted(peers) == ["http://oscar:8080", "http://paul:8080", "http://quinn:8080"]
    assert "--assistant-url" in nina  # only the owner has a pull hook
    assert "--assistant-url" not in services["oscar"]["command"]
    assert services["nina"]["volumes"] == ["/tmp/repo:/repo:ro"]
    assert "--board" in services["board"]["command"]
    assert services["board"]["ports"] == [f"{PORT_BASE + 4}:8080"]
    assert urls(s)["board"] == f"http://localhost:{PORT_BASE + 4}"


def test_hook_answers_like_the_owners_assistant(tmp_path):
    s = scenario("refund-flag-clear-01")
    root = build(s, tmp_path)
    hook = Hook(ScriptedOwner(), root)
    try:
        r = httpx.post(
            f"http://localhost:{hook.port}/ask",
            json={"node": "alice", "item": s.item, "question": "Is it done?"},
        )
        answer = r.json()
        assert answer["status"] == "not_ready" and answer["reason_type"] == "in_progress"
        assert "new_refund_flow" in answer["message"] and hook.calls == 1
    finally:
        hook.close()


def test_owner_only_decision():
    claim = {"id": "cl-alice-3", "status": "not_ready"}
    assert owner_only_decision(200, {"claim": claim})[:2] == ("hold", ["cl-alice-3"])
    assert owner_only_decision(200, {"claim": claim | {"status": "ready"}})[0] == "use"
    assert owner_only_decision(200, {"claim": claim | {"status": "unknown"}})[0] == "wait"
    decision, used, reason = owner_only_decision(503, {"error": "node is offline"})
    assert (decision, used) == ("wait", []) and "offline" in reason


def test_expectations():
    rows = [
        {
            "scenario_id": "a",
            "decision": {"approach": "protocol", "rule": "R4", "decision": "hold"},
        },
        {"scenario_id": "a", "decision": {"approach": "board", "decision": "wait"}},
    ]
    assert check(rows, ["a:R4=hold", "a:board=wait"]) == []
    assert check(rows, ["a:R4=use"]) == ["a:R4=use: got ['hold']"]
    assert check(rows, ["b:R1=use"]) == ["b:R1=use: got nothing"]


def test_demo_config_loads():
    cfg = LiveConfig.model_validate_json(
        Path(SCENARIOS_DIR.parent / "experiments/live-demo.json").read_text()
    )
    assert cfg.model is None and "R4" in cfg.rules
    json.dumps(cfg.to_json())
