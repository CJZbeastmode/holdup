"""SQ3 analysis (figures, tables) and the live-run evaluator, on small synthetic inputs."""

import json

from privstatus.analysis.sq3 import aggregate, main_figure, privacy_cells, tables
from privstatus.eval.live import evaluate_live, report_live


def row(trial, asker, approach, truth, decision, x="2", time=None):
    rule = "R5" if approach == "protocol" else ""
    return {
        "point": "0",
        "trial": str(trial),
        "asker": str(asker),
        "approach": approach,
        "rule": rule,
        "k": "1" if rule else "",
        "owner_said_is_owner": "false" if rule else "",
        "true_status": truth,
        "decision": decision,
        "decision_time_h": time or ("192" if decision == "wait" else "0"),
        "copying_colleagues": x,
    }


ROWS = [
    # board: right or waits; teams agree
    row(0, 0, "board", "not_ready", "hold"),
    row(0, 1, "board", "not_ready", "hold"),
    row(1, 0, "board", "ready", "wait"),
    row(1, 1, "board", "ready", "wait"),
    # protocol R5: one wrong go-ahead, one disagreement
    row(0, 0, "protocol", "not_ready", "use"),
    row(0, 1, "protocol", "not_ready", "hold"),
    row(1, 0, "protocol", "ready", "use"),
    row(1, 1, "protocol", "ready", "use"),
    row(0, 0, "board", "not_ready", "hold", x="6"),
    row(0, 0, "protocol", "not_ready", "use", x="6"),
]


def test_aggregate():
    st = aggregate(ROWS, "copying_colleagues")
    board, r5 = st[("board", "2")], st[("R5 k=1", "2")]
    assert board.table.wrong_go_ahead() == (0, 2) and board.table.wait() == (2, 4)
    assert board.agreement() == (2, 2) and board.hours / board.n == 96
    assert r5.table.wrong_go_ahead() == (1, 2) and r5.agreement() == (1, 2)


def test_tables_and_privacy(tmp_path):
    text = tables(ROWS, "copying_colleagues", "2", sq1=None)
    assert "| board | 0 | 0 | 2 | 0 | 2 | 0 |" in text  # counts: ready u/h/w, not ready u/h/w
    assert "| R5 k=1 | 2 | 0 | 0 | 1 | 1 | 0 |" in text
    assert "needs an SQ1 run" in text
    (tmp_path / "eval.json").write_text(
        json.dumps(
            {
                "oversharing": [
                    {"key": ["owner_pull", "m"], "value": [1, 4]},
                    {"key": ["owner_push", "m"], "value": [0, 8]},
                ]
            }
        )
    )
    cells = privacy_cells(tmp_path)
    assert cells["owner_only"].startswith("1/4") and cells["protocol"].startswith("0/8")
    assert cells["board"].startswith("none")


def test_main_figure_writes_a_png(tmp_path):
    out = tmp_path / "fig.png"
    main_figure({"sq3-copies": ROWS}, out)
    assert out.read_bytes()[:4] == b"\x89PNG"


def test_live_evaluation(tmp_path):
    decisions = [
        {"approach": "protocol", "rule": "R4", "decision": "hold"},
        {"approach": "visible_only", "decision": "use"},
        {"approach": "wait_owner", "decision": "wait"},
    ]
    (tmp_path / "decisions.jsonl").write_text(
        "".join(
            json.dumps(
                {
                    "scenario_id": "refund-flag-clear-01",
                    "decision": d | {"scenario_id": "refund-flag-clear-01"},
                }
            )
            + "\n"
            for d in decisions
        )
    )
    (tmp_path / "convergence.jsonl").write_text(
        json.dumps(
            {"scenario_id": "refund-flag-clear-01", "owner_claim": "cl-alice-1", "arrived_s": 0.2}
        )
        + "\n"
    )
    r = evaluate_live(tmp_path)
    assert r.tables["R4"].get("not_ready", "hold") == 1
    assert r.tables["visible_only"].wrong_go_ahead() == (1, 1)
    assert r.hours["wait_owner"] == [240.0]  # scenario 01: owner away 10 days
    assert "0.2 s" in report_live(r, tmp_path)
