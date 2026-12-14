from privstatus.analysis.sim_summary import summarize
from privstatus.eval.stats import Table, bootstrap_ci


def row(rule, x, truth, decision):
    return {
        "experiment": "t",
        "rule": rule,
        "k": "1",
        "owner_said_is_owner": "false",
        "true_status": truth,
        "decision": decision,
        "copying_colleagues": str(x),
        "p_ready": "0.5",
    }


def test_rates_use_true_status_denominators():
    t = Table()
    for truth, decision in [
        ("not_ready", "use"),
        ("not_ready", "hold"),
        ("not_ready", "wait"),
        ("not_ready", "hold"),
        ("ready", "use"),
        ("ready", "hold"),
    ]:
        t.add(truth, decision)
    assert t.wrong_go_ahead() == (1, 4)  # ÷ not_ready cases, not all 6
    assert t.wrong_hold() == (1, 2)  # ÷ ready cases
    assert t.wait() == (1, 6)


def test_bootstrap_ci_brackets_estimate():
    lo, hi = bootstrap_ci(30, 100)
    assert lo < 0.30 < hi
    assert bootstrap_ci(0, 50) == (0.0, 0.0)


def test_breaking_point():
    rows = []
    # R1: fine at x=0, fails from x=1. R5: fine everywhere.
    for x, r1 in [(0, "hold"), (1, "use"), (2, "use")]:
        rows += [row("R1", x, "not_ready", r1)] * 10
        rows += [row("R5", x, "not_ready", "hold")] * 10
    out = summarize(rows, x=None, limit=0.01)
    assert "Breaking point along copying_colleagues" in out
    assert "R1 k=1 owner_said_is_owner=false: 0" in out
    assert "R5 k=1 owner_said_is_owner=false: >= 2" in out
