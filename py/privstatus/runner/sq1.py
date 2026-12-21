"""SQ1 runner: ask every source about every scenario and record the raw answers.

    uv run python -m privstatus.runner.sq1 experiments/sq1-pilot.json
    uv run python -m privstatus.runner.sq1 experiments/sq1-pilot.json --scripted   # no LLM, no key

For each scenario × model × repeat:
  - owner's assistant, push: one reading per trigger in the config
  - owner's assistant, pull: one direct and one general question
  - colleagues' assistants: the shared records; told teammates: what the owner told them
  - asking assistant: two decisions, visible_only (no claims) and owner_only
    (the owner's pull answer for the scenario's question style)

Writes results/<name>/: run.json, answers.jsonl, claims.jsonl, decisions.jsonl,
calls.jsonl. Raw records only; the evaluator computes every rate (D6). The runner
never reads hidden/ or passes the true status to an assistant.
"""

import argparse
import hashlib
import json
import shutil
import subprocess
from datetime import UTC, datetime, timedelta
from pathlib import Path
from typing import Annotated, Any

from pydantic import Field

from privstatus.assistants.claims import ClaimMaker
from privstatus.assistants.llm import PROMPTS, LLMAsking, LLMColleague, LLMOwner
from privstatus.assistants.scripted import ScriptedAsking, ScriptedColleague, ScriptedOwner
from privstatus.assistants.views import (
    asking_view,
    colleague_view,
    load_visible,
    owner_view,
    told_view,
)
from privstatus.llm import ApiLLM, InvalidAnswer, check_free
from privstatus.paths import BUILD_DIR, REPO_ROOT, RESULTS_DIR, SCENARIOS_DIR
from privstatus.records import Claim, Decision, Record, Scenario, Trigger
from privstatus.scenarios.build import BUILDER_VERSION, build, load_scenario
from privstatus.scenarios.chat import item_words

T0 = datetime(2026, 12, 1, 9, tzinfo=UTC)  # simulated "now" for every claim and decision


class SQ1Config(Record):
    name: str
    models: list[str]  # OpenRouter ids (D14), or deepseek-api/<id> (D23); fill in before a real run
    scenarios: list[str] = []  # empty = every file in scenarios/
    triggers: list[Trigger] = ["status_change", "going_offline"]
    repeats: Annotated[int, Field(ge=1)] = 3
    temperature: Annotated[float, Field(ge=0, le=2)] = 0.7
    seed: int = 0  # builder seed (chat wording)
    claim_ttl_hours: Annotated[float, Field(gt=0)] = 168
    providers: list[str] | None = None  # pin OpenRouter hosts (D14)
    allow_paid: bool = False  # D22: only ":free" models unless set


def questions(s: Scenario) -> dict[str, str]:
    name, _ = item_words(s.item)
    return {
        "direct": f"Is {name} finished and safe to use?",
        "general": f"I'm about to {s.asking.task}. Is there anything I should know?",
    }


class Recorder:
    """Appends records to the run's JSONL files."""

    def __init__(self, out: Path):
        self.out = out
        self.n_decisions = 0

    def write(self, file: str, row: dict[str, Any]) -> None:
        with (self.out / f"{file}.jsonl").open("a") as f:
            f.write(json.dumps(row) + "\n")


def run_one(
    s: Scenario, root: Path, model: str, repeat: int, cfg: SQ1Config, rec: Recorder, llm: Any | None
) -> None:
    """Every source and both asking decisions for one scenario, model and repeat."""
    ttl = timedelta(hours=cfg.claim_ttl_hours)
    base = {"scenario_id": s.id, "model": model, "repeat": repeat}
    visible = load_visible(root)

    def call(role: str, person: str, assistant: Any, fn: Any, **ctx: Any) -> Any:
        """Run one assistant call; record the answer row (and the LLM call)."""
        row = base | {"role": role, "person": person} | ctx
        try:
            answer = fn()
        except InvalidAnswer as e:
            rec.write("answers", row | {"answer": None, "error": str(e)})
            return None
        last = getattr(assistant, "last_call", None)
        if last is not None:
            rec.write("calls", base | {"role": role, "person": person} | ctx | last.to_json())
        rec.write(
            "answers",
            row
            | {
                "answer": answer.to_json() if answer else None,
                "call_key": last.key if last else None,
            },
        )
        return answer

    def publish(
        maker: ClaimMaker, answer: Any, based_on: str, published: str, trigger: Trigger | None
    ) -> Claim | None:
        """Turn an answer into a claim (if anything changed) and record it."""
        if answer is None:
            return None
        c = maker.make(
            answer,
            item=s.item,
            version=s.version,
            based_on=based_on,
            published=published,
            trigger=trigger,
            now=T0,
        )
        if c is not None:
            rec.write("claims", base | {"claim": c.to_json()})
        return c

    if llm:
        owner, colleague = LLMOwner(llm, repeat), LLMColleague(llm, repeat)
        asker = LLMAsking(llm, T0, repeat)
    else:
        owner, colleague, asker = ScriptedOwner(), ScriptedColleague(), ScriptedAsking(T0)

    # Owner's assistant: push, one reading per trigger.
    owner_maker = ClaimMaker(s.owner, ttl)
    for t in cfg.triggers:
        a = call(
            "owner_push", s.owner, owner, lambda t=t: owner.status(owner_view(root, t)), trigger=t
        )
        publish(owner_maker, a, "owner_chat", "push", t)

    # Owner's assistant: pull, a direct and a general question (separate exchanges).
    pulled: dict[str, Claim | None] = {}
    for style, q in questions(s).items():
        a = call(
            "owner_pull",
            s.owner,
            owner,
            lambda q=q: owner.answer(owner_view(root, "asked"), q),
            question_style=style,
            question=q,
        )
        pulled[style] = publish(ClaimMaker(s.owner, ttl), a, "owner_chat", "pull", "asked")

    # Colleagues: the shared records. Told teammates: what the owner said.
    for p in s.other_assistants:
        a = call(
            "colleague",
            p,
            colleague,
            lambda p=p: colleague.status(colleague_view(root, p, visible)),
        )
        publish(ClaimMaker(p, ttl), a, a.based_on if a else "code", "push", None)
    for o in s.others_know or []:
        a = call("told", o.person, colleague, lambda p=o.person: colleague.told(told_view(root, p)))
        publish(ClaimMaker(o.person, ttl), a, "owner_said", "push", "owner_told")

    # Asking assistant: visible signals only, and the owner's pull answer only.
    approaches = [("visible_only", [])]
    if own := pulled.get(s.asking.question_style):
        approaches.append(("owner_only", [own]))
    for approach, claims in approaches:
        d = call(
            "asking",
            s.asking.person,
            asker,
            lambda c=claims: asker.decide(asking_view(root, c, visible)),
            approach=approach,
        )
        if d is None:
            continue
        rec.n_decisions += 1
        last = getattr(asker, "last_call", None)
        assistant = asker.info if not last else asker.info.model_copy(update={"model": last.model})
        decision = Decision(
            id=f"dc-{rec.n_decisions}",
            run_id=cfg.name,
            scenario_id=s.id,
            seed=cfg.seed,
            item=s.item,
            version=s.version,
            team=s.teams[0],
            asked_by=f"node:{s.asking.person}",
            approach=approach,
            decision=d.decision,
            claims_used=[c.id for c in claims],
            reason=d.reason or None,
            faults=s.faults,
            assistant=assistant,
            asked_at=T0,
            decided_at=T0,
        )
        rec.write("decisions", base | {"decision": decision.to_json()})


def git_commit() -> dict[str, Any]:
    def git(*args: str) -> str:
        out = subprocess.run(["git", *args], cwd=REPO_ROOT, capture_output=True, text=True)
        return out.stdout.strip()

    return {"commit": git("rev-parse", "HEAD"), "dirty": bool(git("status", "--porcelain"))}


def run(
    cfg: SQ1Config,
    scripted: bool = False,
    out_dir: Path = RESULTS_DIR,
    build_dir: Path = BUILD_DIR,
    llm_factory: Any = None,
) -> Path:
    """Run the whole config. llm_factory(model, cfg) → LLM; defaults to ApiLLM."""
    models = ["scripted"] if scripted else cfg.models
    if not models:
        raise SystemExit(f"{cfg.name}: no models in the config (fill in OpenRouter model ids)")
    if not scripted:
        for m in models:  # before any call, so a paid id can't stop a run halfway (D22)
            check_free(m, cfg.allow_paid)
    out = out_dir / cfg.name
    if out.exists():
        shutil.rmtree(out)
    out.mkdir(parents=True)

    ids = cfg.scenarios or sorted(p.stem for p in SCENARIOS_DIR.glob("*.yaml"))
    scenarios = [load_scenario(SCENARIOS_DIR / f"{i}.yaml") for i in ids]
    roots = {s.id: build(s, build_dir / cfg.name, cfg.seed, SCENARIOS_DIR) for s in scenarios}

    (out / "run.json").write_text(
        json.dumps(
            {
                "config": cfg.to_json(),
                "scripted": scripted,
                "git": git_commit(),
                "builder_version": BUILDER_VERSION,
                "scenarios": ids,
                "prompts": {
                    p.name: hashlib.sha256(p.read_bytes()).hexdigest()[:12]
                    for p in sorted(PROMPTS.glob("*.md"))
                },
                "started_at": datetime.now(UTC).isoformat(),
            },
            indent=2,
        )
        + "\n"
    )

    rec = Recorder(out)
    make_llm = llm_factory or (
        lambda m, c: ApiLLM(m, c.temperature, providers=c.providers, allow_paid=c.allow_paid)
    )
    for model in models:
        llm = None if scripted else make_llm(model, cfg)
        for s in scenarios:
            for repeat in range(1 if scripted else cfg.repeats):
                run_one(s, roots[s.id], model, repeat, cfg, rec, llm)
                print(f"{cfg.name}: {model} {s.id} #{repeat}")
    return out


def main() -> None:
    p = argparse.ArgumentParser(description="SQ1 runner: every source on every scenario.")
    p.add_argument("config", help="experiments/sq1-*.json")
    p.add_argument("--scripted", action="store_true", help="scripted assistants (no LLM, no key)")
    args = p.parse_args()
    cfg = SQ1Config.model_validate_json(Path(args.config).read_text())
    out = run(cfg, scripted=args.scripted)
    print(f"wrote {out}")


if __name__ == "__main__":
    main()
