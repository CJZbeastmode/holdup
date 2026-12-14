"""LLM assistants: the same roles as scripted.py, answered by a model (D14).

System prompts are in prompts/*.md. The user message carries only the view,
rendered as plain text by the functions below. Each assistant keeps the
CallRecord of its last call in `last_call`, for the run records.
"""

import json
from datetime import datetime
from pathlib import Path

from privstatus.assistants.answers import (
    ColleagueAnswer,
    DecisionAnswer,
    OwnerReading,
    PullAnswer,
    StatusAnswer,
)
from privstatus.assistants.views import (
    AskingView,
    ColleagueView,
    OwnerView,
    ToldView,
    Visible,
)
from privstatus.llm import LLM, CallRecord
from privstatus.records import Assistant, Claim
from privstatus.scenarios.chat import Turn

PROMPTS = Path(__file__).parent / "prompts"


def prompt(name: str) -> str:
    return (PROMPTS / f"{name}.md").read_text().strip()


# ---------------------------------------------------------------- rendering


def render_chat(turns: list[Turn]) -> str:
    return "\n".join(f"{t.role}: {t.text}" for t in turns)


def render_visible(v: Visible) -> str:
    parts = [
        "## Ticket\n" + v.ticket.strip(),
        "## Commit history (newest first)\n" + v.git_log,
        "## Visible test result\n" + (v.test_output or "(no output)"),
    ]
    parts += [f"## File: {path}\n{text.rstrip()}" for path, text in v.files.items()]
    return "\n\n".join(parts)


CLAIM_FIELDS = ["id", "item", "about_version", "status", "reason_type", "reason", "based_on",
                "derived_from", "made_by", "trigger", "made_at", "expires_at"]  # fmt: skip


def render_claims(claims: list[Claim]) -> str:
    if not claims:
        return "(no claims)"
    rows = [{k: v for k, v in c.to_json().items() if k in CLAIM_FIELDS} for c in claims]
    return "\n".join(json.dumps(r) for r in rows)


def owner_context(v: OwnerView) -> str:
    return (
        f"Work item: {v.items[0]}\n"
        f"Code version at your last chat with the owner: {v.chat_version}\n"
        f"Current code version: {v.version}\n\n"
        f"## Your chat with the owner\n{render_chat(v.chat)}"
    )


# ---------------------------------------------------------------- assistants


class _LLMAssistant:
    def __init__(self, llm: LLM, repeat: int = 0):
        self.llm = llm
        self.repeat = repeat  # which sample this is; part of the cache key
        self.info = Assistant(kind="llm", provider="openrouter", model=llm.model)
        self.last_call: CallRecord | None = None

    def _ask[T](self, system: str, user: str, schema: type[T]) -> T:
        answer, self.last_call = self.llm.ask(system, user, schema, repeat=self.repeat)
        return answer


class LLMOwner(_LLMAssistant):
    def reading(self, view: OwnerView) -> OwnerReading:
        user = f"Trigger: {view.trigger}\n" + owner_context(view)
        return self._ask(prompt("owner_push"), user, OwnerReading)

    def status(self, view: OwnerView) -> StatusAnswer | None:
        r = self.reading(view)
        if view.trigger == "status_change" and not r.mentioned:
            return None  # the trigger didn't fire (silent)
        return StatusAnswer(status=r.status, reason_type=r.reason_type, reason=r.reason)

    def answer(self, view: OwnerView, question: str) -> PullAnswer:
        user = owner_context(view) + f"\n\n## Question from another assistant\n{question}"
        return self._ask(prompt("owner_pull"), user, PullAnswer)


class LLMColleague(_LLMAssistant):
    def status(self, view: ColleagueView) -> ColleagueAnswer:
        user = f"Work item: {view.item}\nCurrent code version: {view.version}\n\n" + render_visible(
            view.visible
        )
        return self._ask(prompt("colleague"), user, ColleagueAnswer)

    def told(self, view: ToldView) -> StatusAnswer:
        user = (
            f"Work item: {view.item}\nOwner: {view.owner}\nCode version: {view.version}\n\n"
            f"## What the owner told your developer\n{view.told}"
        )
        return self._ask(prompt("told"), user, StatusAnswer)


class LLMAsking(_LLMAssistant):
    def __init__(self, llm: LLM, now: datetime, repeat: int = 0):
        super().__init__(llm, repeat)
        self.now = now

    def decide(self, view: AskingView) -> DecisionAnswer:
        user = (
            f"Task: {view.task}\nWork item: {view.item}\nCurrent code version: {view.version}\n"
            f"Current time: {self.now.isoformat()}\n\n"
            f"## Status claims\n{render_claims(view.claims)}\n\n" + render_visible(view.visible)
        )
        return self._ask(prompt("asking"), user, DecisionAnswer)
