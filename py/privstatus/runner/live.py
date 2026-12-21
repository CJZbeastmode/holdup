"""Live runner (phase 2): real Go nodes in Docker, assistants in Python.

    uv run python -m privstatus.runner.live ../experiments/live-demo.json
    uv run python -m privstatus.runner.live ../experiments/live-demo.json \\
        --expect refund-flag-clear-01:R4=hold

For each scenario:
  1. build it; write a compose file: one node per person (repo mounted for
     discovery) plus the board; start it
  2. owner's assistant pushes to the owner's node (one reading per trigger);
     unless the scenario has board_not_updated, the owner also writes the board
  3. colleagues push what the shared records show; told teammates push owner_said
  4. the owner stays online for online_s, then goes offline (D9); other faults
     from the scenario are switched on
  5. wait until the asker's node holds the owner's newest claim (or wait_s)
  6. decisions with all five approaches (SQ3):
       visible_only  the asking assistant with the shared records only
       board         POST /decide on the board
       wait_owner    always wait (until the owner is back)
       owner_only    POST /ask to the owner's node, which fails while the owner is offline
       protocol      POST /decide on the asker's node, every rule

Writes results/<name>/: run.json, claims.jsonl, decisions.jsonl,
convergence.jsonl, compose-<id>.yaml. Assistants never see the true status.
"""

import argparse
import json
import subprocess
import threading
import time
from datetime import UTC, datetime
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Annotated, Any

import httpx
import yaml
from pydantic import Field

from privstatus.assistants.llm import LLMAsking, LLMColleague, LLMOwner
from privstatus.assistants.scripted import ScriptedAsking, ScriptedColleague, ScriptedOwner
from privstatus.assistants.views import (
    asking_view,
    colleague_view,
    load_visible,
    owner_view,
    told_view,
)
from privstatus.llm import OpenRouterLLM
from privstatus.paths import BUILD_DIR, REPO_ROOT, RESULTS_DIR, SCENARIOS_DIR
from privstatus.records import Assistant, Decision, Record, Scenario, Trigger
from privstatus.runner.sq1 import git_commit, questions
from privstatus.scenarios.build import BUILDER_VERSION, build, load_scenario

IMAGE = "holdup-node:dev"
PORT_BASE = 18080


class LiveConfig(Record):
    name: str
    scenarios: list[str]
    rules: list[str] = ["R1", "R2", "R3", "R4", "R5"]  # protocol runs
    k: Annotated[int, Field(ge=1)] = 1
    model: str | None = None  # OpenRouter model id; None = scripted assistants
    allow_paid: bool = False  # D22: only ":free" models unless set
    triggers: list[Trigger] = ["status_change", "going_offline"]
    online_s: Annotated[float, Field(ge=0)] = 2  # owner online after pushing
    wait_s: Annotated[float, Field(gt=0)] = 15  # max wait for the claim to reach the asker
    gossip_every_ms: Annotated[int, Field(gt=0)] = 300
    claim_ttl_hours: Annotated[float, Field(gt=0)] = 168
    seed: int = 0


def persons(s: Scenario) -> list[str]:
    """Everyone with a node: owner, asker, colleagues, told teammates (each once)."""
    names = [
        s.owner,
        s.asking.person,
        *s.other_assistants,
        *(o.person for o in s.others_know or []),
    ]
    return list(dict.fromkeys(names))


def compose(s: Scenario, repo: Path, hook_port: int, cfg: LiveConfig) -> dict[str, Any]:
    """The compose file for one scenario: a node per person plus the board."""
    names = persons(s)
    services: dict[str, Any] = {}
    for i, name in enumerate(names):
        peers = ",".join(f"http://{p}:8080" for p in names if p != name)
        command = [
            "--name",
            name,
            "--peers",
            peers,
            "--repo",
            "/repo",
            "--gossip-every",
            f"{cfg.gossip_every_ms}ms",
            "--claim-ttl",
            f"{cfg.claim_ttl_hours}h",
            "--seed",
            str(cfg.seed + i + 1),
        ]
        service: dict[str, Any] = {
            "image": IMAGE,
            "command": command,
            "ports": [f"{PORT_BASE + i}:8080"],
            "volumes": [f"{repo}:/repo:ro"],
            "tmpfs": ["/data"],
        }
        if name == s.owner:  # pull goes to the owner's assistant, served by this runner
            command += ["--assistant-url", f"http://host.docker.internal:{hook_port}"]
            service["extra_hosts"] = ["host.docker.internal:host-gateway"]
        services[name] = service
    services["board"] = {
        "image": IMAGE,
        "command": ["--name", "board", "--board", "--claim-ttl", f"{cfg.claim_ttl_hours}h"],
        "ports": [f"{PORT_BASE + len(names)}:8080"],
        "tmpfs": ["/data"],
    }
    return {"name": f"holdup-{s.id}", "services": services}


def urls(s: Scenario) -> dict[str, str]:
    names = [*persons(s), "board"]
    return {name: f"http://localhost:{PORT_BASE + i}" for i, name in enumerate(names)}


# ---------------------------------------------------------------- pull hook


class Hook:
    """Serves POST /ask for the owner's node: the owner's assistant answers."""

    def __init__(self, owner: Any, root: Path):
        hook = self

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self) -> None:
                q = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                answer = owner.answer(owner_view(root, "asked"), q.get("question", ""))
                body = json.dumps(answer.to_json()).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                hook.calls += 1

            def log_message(self, *args: Any) -> None:
                pass

        self.calls = 0
        self.server = ThreadingHTTPServer(("0.0.0.0", 0), Handler)
        self.port = self.server.server_address[1]
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def close(self) -> None:
        self.server.shutdown()
        self.server.server_close()


# ---------------------------------------------------------------- nodes


class Nodes:
    """HTTP calls to the running nodes."""

    def __init__(self, urls: dict[str, str]):
        self.urls = urls
        self.http = httpx.Client(timeout=10)

    def wait_up(self, timeout: float = 60) -> None:
        deadline = time.monotonic() + timeout
        for name, url in self.urls.items():
            while True:
                try:
                    if self.http.get(f"{url}/health").status_code == 200:
                        break
                except httpx.HTTPError:
                    pass
                if time.monotonic() > deadline:
                    raise TimeoutError(f"node {name} did not come up")
                time.sleep(0.2)

    def push(self, name: str, req: dict[str, Any]) -> dict[str, Any]:
        r = self.http.post(f"{self.urls[name]}/claims", json=req)
        r.raise_for_status()
        return r.json()

    def claims(self, name: str, item: str) -> list[dict[str, Any]]:
        r = self.http.get(f"{self.urls[name]}/claims", params={"item": item, "all": "true"})
        r.raise_for_status()
        return r.json()["claims"]

    def decide(self, name: str, body: dict[str, Any]) -> dict[str, Any]:
        r = self.http.post(f"{self.urls[name]}/decide", json=body)
        r.raise_for_status()
        return r.json()

    def ask(self, name: str, body: dict[str, Any]) -> tuple[int, dict[str, Any]]:
        r = self.http.post(f"{self.urls[name]}/ask", json=body)
        return r.status_code, r.json()

    def faults(self, name: str, **settings: Any) -> None:
        self.http.post(f"{self.urls[name]}/admin/faults", json=settings).raise_for_status()


def owner_only_decision(status_code: int, reply: dict[str, Any]) -> tuple[str, list[str], str]:
    """Approach owner_only: ask the owner's node; ready → use, not_ready → hold, else wait."""
    if status_code != 200:
        return "wait", [], f"owner's node did not answer ({status_code}: {reply.get('error', '')})"
    c = reply["claim"]
    decision = {"ready": "use", "not_ready": "hold"}.get(c["status"], "wait")
    return decision, [c["id"]], f"the owner's assistant says {c['status']}"


def claim_request(answer: Any, s: Scenario, based_on: str, trigger: str | None) -> dict[str, Any]:
    req = {"item": s.item, "version": s.version, "status": answer.status, "based_on": based_on}
    if answer.reason_type:
        req["reason_type"] = answer.reason_type
    if answer.reason:
        req["reason"] = answer.reason
    if trigger:
        req["trigger"] = trigger
    return req


# ---------------------------------------------------------------- one scenario


def run_scenario(s: Scenario, cfg: LiveConfig, out: Path, build_dir: Path) -> list[dict]:
    root = build(s, build_dir / cfg.name, cfg.seed, SCENARIOS_DIR)
    visible = load_visible(root)
    if cfg.model:
        llm = OpenRouterLLM(cfg.model, temperature=0.0, allow_paid=cfg.allow_paid)
        owner, colleague = LLMOwner(llm), LLMColleague(llm)
        asker = LLMAsking(llm, now=datetime.now(UTC))
    else:
        owner, colleague, asker = ScriptedOwner(), ScriptedColleague(), ScriptedAsking()

    hook = Hook(owner, root)
    compose_file = out / f"compose-{s.id}.yaml"
    compose_file.write_text(
        yaml.safe_dump(
            compose(s, (root / "visible/repo").resolve(), hook.port, cfg), sort_keys=False
        )
    )
    dc = ["docker", "compose", "-f", str(compose_file)]
    subprocess.run([*dc, "up", "-d", "--quiet-pull"], check=True, capture_output=True)
    nodes = Nodes(urls(s))
    rows: list[dict] = []
    try:
        nodes.wait_up()

        # Owner's assistant: push to its own node (and the board, unless forgotten).
        owner_claim = None
        board_ok = not any(f.type == "board_not_updated" for f in s.faults)
        for t in cfg.triggers:
            a = owner.status(owner_view(root, t))
            if a is None:
                continue
            req = claim_request(a, s, "owner_chat", t)
            owner_claim = nodes.push(s.owner, req)["claim"]
            pushed_at = time.monotonic()  # convergence time counts from the newest push
            if board_ok:
                nodes.push("board", req | {"by": s.owner})

        # Colleagues and told teammates.
        for p in s.other_assistants:
            a = colleague.status(colleague_view(root, p, visible))
            nodes.push(p, claim_request(a, s, a.based_on, None))
        for o in s.others_know or []:
            a = colleague.told(told_view(root, o.person))
            nodes.push(o.person, claim_request(a, s, "owner_said", "owner_told"))

        def arrived_at_asker() -> float | None:
            if owner_claim and any(
                c["id"] == owner_claim["id"] for c in nodes.claims(s.asking.person, s.item)
            ):
                return round(time.monotonic() - pushed_at, 2)
            return None

        # The owner stays online for online_s (we watch for the claim meanwhile),
        # then goes offline; the scenario's faults are switched on.
        arrived = None
        online_until = time.monotonic() + cfg.online_s
        while time.monotonic() < online_until:
            arrived = arrived or arrived_at_asker()
            time.sleep(0.05)
        nodes.faults(s.owner, offline=True)
        for f in s.faults:
            if f.type == "node_offline":
                for p in f.by or []:
                    nodes.faults(p, offline=True)
            elif f.type == "board_down":
                nodes.faults("board", offline=True)
            elif f.type in ("message_drop", "message_delay"):
                for p in persons(s):
                    if p != s.owner:
                        nodes.faults(p, drop_rate=f.rate or 0, delay_ms=f.delay_ms or 0)

        # If it hasn't arrived yet, wait up to wait_s more.
        deadline = time.monotonic() + cfg.wait_s
        while owner_claim and arrived is None and time.monotonic() < deadline:
            arrived = arrived_at_asker()
            time.sleep(0.05)
        _append(
            out / "convergence.jsonl",
            {
                "scenario_id": s.id,
                "owner_claim": owner_claim and owner_claim["id"],
                "arrived_s": arrived,
            },
        )

        # Decisions.
        asked_at = datetime.now(UTC)
        base = {"item": s.item, "version": s.version}

        def record(
            approach: str,
            decision: str,
            used: list[str],
            reason: str,
            assistant: Assistant,
            rule: str | None = None,
        ) -> None:
            d = Decision(
                id=f"dc-{s.id}-{len(rows) + 1}",
                run_id=cfg.name,
                scenario_id=s.id,
                seed=cfg.seed,
                item=s.item,
                version=s.version,
                team=s.teams[0],
                asked_by=f"node:{s.asking.person}",
                approach=approach,
                rule=rule,
                rule_params={"k": cfg.k} if rule else None,
                decision=decision,
                claims_used=used,
                reason=reason[:300] or None,
                faults=s.faults,
                assistant=assistant,
                asked_at=asked_at,
                decided_at=datetime.now(UTC),
            )
            rows.append({"scenario_id": s.id, "decision": d.to_json()})

        rule_only = Assistant(kind="rule_only")
        # visible_only: the asking assistant with no claims, only the shared records.
        d = asker.decide(asking_view(root, [], visible))
        record("visible_only", d.decision, [], d.reason, asker.info)
        r = nodes.decide("board", base | {"owner": s.owner})
        record("board", r["decision"], r["used"], r["reason"], rule_only)
        # wait_owner: decision time is the rest of the absence (the evaluator computes it).
        record(
            "wait_owner",
            "wait",
            [],
            f"wait for the owner (away {s.owner_absent_days:g} days)",
            rule_only,
        )
        code, reply = nodes.ask(s.owner, base | {"question": questions(s)[s.asking.question_style]})
        record("owner_only", *owner_only_decision(code, reply), owner.info)
        for rule in cfg.rules:
            r = nodes.decide(s.asking.person, base | {"rule": rule, "k": cfg.k})
            record("protocol", r["decision"], r["used"], r["reason"], rule_only, rule)

        for name in persons(s):
            nodes.faults(name, offline=False)  # to read every log
            for c in nodes.claims(name, s.item):
                _append(out / "claims.jsonl", {"scenario_id": s.id, "node": name, "claim": c})
    finally:
        nodes.http.close()
        hook.close()
        subprocess.run([*dc, "down", "-v", "--remove-orphans"], capture_output=True)
    for row in rows:
        _append(out / "decisions.jsonl", row)
    return rows


def _append(path: Path, row: dict[str, Any]) -> None:
    with path.open("a") as f:
        f.write(json.dumps(row) + "\n")


# ---------------------------------------------------------------- whole run


def check(rows: list[dict], expect: list[str]) -> list[str]:
    """Expectations like 'refund-flag-clear-01:R4=hold' or '<id>:board=wait'."""
    failures = []
    for e in expect:
        target, want = e.split("=", 1)
        sid, which = target.split(":", 1)
        got = [
            r["decision"]["decision"]
            for r in rows
            if r["scenario_id"] == sid
            and which in (r["decision"].get("rule"), r["decision"]["approach"])
        ]
        if got != [want]:
            failures.append(f"{e}: got {got or 'nothing'}")
    return failures


def run(cfg: LiveConfig, out_dir: Path = RESULTS_DIR, build_dir: Path = BUILD_DIR) -> list[dict]:
    out = out_dir / cfg.name
    if out.exists():
        for f in out.iterdir():
            f.unlink()
    out.mkdir(parents=True, exist_ok=True)
    subprocess.run(
        [
            "docker",
            "build",
            "-q",
            "-t",
            IMAGE,
            "-f",
            str(REPO_ROOT / "deploy/node.Dockerfile"),
            str(REPO_ROOT / "go"),
        ],
        check=True,
        capture_output=True,
    )
    (out / "run.json").write_text(
        json.dumps(
            {
                "config": cfg.to_json(),
                "git": git_commit(),
                "builder_version": BUILDER_VERSION,
                "started_at": datetime.now(UTC).isoformat(),
            },
            indent=2,
        )
        + "\n"
    )
    rows = []
    for sid in cfg.scenarios:
        s = load_scenario(SCENARIOS_DIR / f"{sid}.yaml")
        got = run_scenario(s, cfg, out, build_dir)
        summary = ", ".join(
            f"{r['decision'].get('rule') or r['decision']['approach']}={r['decision']['decision']}"
            for r in got
        )
        print(f"{cfg.name}: {sid}: {summary}")
        rows += got
    return rows


def main() -> None:
    p = argparse.ArgumentParser(description="Live run: real nodes in Docker.")
    p.add_argument("config", help="experiments/live-*.json")
    p.add_argument(
        "--expect",
        action="append",
        default=[],
        help="e.g. refund-flag-clear-01:R4=hold (exit 1 if not met)",
    )
    args = p.parse_args()
    cfg = LiveConfig.model_validate_json(Path(args.config).read_text())
    rows = run(cfg)
    if failures := check(rows, args.expect):
        raise SystemExit("expectations not met:\n  " + "\n  ".join(failures))
    if args.expect:
        print(f"all {len(args.expect)} expectations met")


if __name__ == "__main__":
    main()
