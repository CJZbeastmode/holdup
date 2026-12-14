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
    assert "R1 k=1: 0" in out
    assert "R5 k=1: >= 2" in out


def test_convergence_counts_each_trial_once():
    from privstatus.analysis.sim_summary import convergence

    def row(point, trial, rule, conv, nodes):
        return {
            "point": point,
            "trial": trial,
            "rule": rule,
            "extra_nodes": nodes,
            "owner_claim_converged_h": conv,
        }

    rows = [
        row("0", "0", "R1", "1", "2"),
        row("0", "0", "R4", "1", "2"),  # same trial, 2 rules
        row("0", "1", "R1", "3", "2"),
        row("0", "1", "R4", "3", "2"),
        row("1", "0", "R1", "", "8"),
        row("1", "0", "R4", "", "8"),  # never
    ]
    text = convergence(rows)
    lines = [line for line in text.splitlines() if line.startswith(("2 ", "8 "))]
    assert lines[0].split()[:4] == ["2", "2", "3", "3"]  # n=2 trials, median 3 (upper), p90 3
    assert "1/1" in lines[1]  # never


def sq3_row(trial, asker, approach, decision, time="0"):
    rule = "R4" if approach == "protocol" else ""
    return {
        "experiment": "t",
        "point": "0",
        "trial": str(trial),
        "asker": str(asker),
        "approach": approach,
        "rule": rule,
        "k": "1" if rule else "",
        "owner_said_is_owner": "false" if rule else "",
        "true_status": "not_ready",
        "decision": decision,
        "decision_time_h": time,
        "p_board_forget": "0.2",
    }


def test_approaches_are_runs():
    from privstatus.analysis.sim_summary import run_of

    assert run_of(sq3_row(0, 0, "board", "wait"))[1] == "board"
    assert run_of(sq3_row(0, 0, "protocol", "hold"))[1] == "R4 k=1"
    old = row("R2", 0, "ready", "use")  # a CSV from before SQ3: no approach column
    assert run_of(old)[1] == "R2 k=1"


def test_agreement_and_decision_time():
    from privstatus.analysis.sim_summary import consistency

    rows = [
        sq3_row(0, 0, "board", "wait", "192"),
        sq3_row(0, 1, "board", "wait", "192"),
        sq3_row(1, 0, "board", "hold"),
        sq3_row(1, 1, "board", "hold"),
        sq3_row(0, 0, "protocol", "hold"),
        sq3_row(0, 1, "protocol", "use"),  # disagree
        sq3_row(1, 0, "protocol", "hold"),
        sq3_row(1, 1, "protocol", "hold"),
    ]
    lines = {line.split()[0]: line for line in consistency(rows).splitlines()[2:]}
    assert "2/2" in lines["board"] and lines["board"].endswith("96.0")  # (192+192+0+0)/4
    assert "1/2" in lines["R4"] and lines["R4"].endswith("0.0")
