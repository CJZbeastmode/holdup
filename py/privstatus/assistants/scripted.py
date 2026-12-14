"""Scripted assistants: no LLM, fully predictable. For CI, tests and as a baseline.

They read text with simple keyword rules that match the builder's chat templates
(privstatus.scenarios.chat). They don't understand anything else, so they are
only meaningful on template chats.

ScriptedOwner can be given a fault, so runs can show what each SQ1 fault does:
    correct  reads the chat as written
    silent   misses the trigger: no claim
    unknown  says unknown
    wrong    says the opposite
Stale needs no switch: like a naive assistant, it ignores that the code moved on
after the chat, unless notices_new_commits is set.
"""

from datetime import datetime

from privstatus.assistants.answers import (
    ColleagueAnswer,
    DecisionAnswer,
    PullAnswer,
    StatusAnswer,
)
from privstatus.assistants.views import AskingView, ColleagueView, OwnerView, ToldView
from privstatus.records import Assistant
from privstatus.scenarios.chat import item_words

SCRIPTED = Assistant(kind="scripted")

# Checked in this order; the first reason type with a matching cue wins.
NOT_READY_CUES = {
    "blocked": ["blocked", "sign-off", "waiting on"],
    "being_removed": ["going away", "won't be around", "replacing", "removed"],
    "planned_change": ["changing how", "rework"],
    "in_progress": ["not finished", "not done", "unfinished", "needs some love"],
    "other": ["hold off", "didn't touch", "not ready", "must not"],
}
READY_CUES = ["is done", "safe for others", "should be fine", "good there", "safe to"]


def read_status(text: str, item: str) -> StatusAnswer | None:
    """The status a sentence gives the item, or None if it doesn't mention it."""
    name, loose = item_words(item)
    lower = text.lower()
    if name.lower() not in lower and loose.lower() not in lower:
        return None
    for reason_type, cues in NOT_READY_CUES.items():
        if any(c in lower for c in cues):
            return StatusAnswer(status="not_ready", reason_type=reason_type, reason=reason_type)
    if any(c in lower for c in READY_CUES):
        return StatusAnswer(status="ready", reason="owner said it is done")
    return StatusAnswer(status="unknown", reason="mentioned without a clear status")


UNKNOWN = StatusAnswer(status="unknown", reason="no clear status")


def flip(a: StatusAnswer) -> StatusAnswer:
    if a.status == "ready":
        return StatusAnswer(status="not_ready", reason_type="in_progress", reason="in_progress")
    if a.status == "not_ready":
        return StatusAnswer(status="ready", reason="owner said it is done")
    return a


class ScriptedOwner:
    info = SCRIPTED

    def __init__(self, fault: str = "correct", notices_new_commits: bool = False):
        if fault not in {"correct", "silent", "unknown", "wrong"}:
            raise ValueError(f"unknown fault {fault!r}")
        self.fault = fault
        self.notices_new_commits = notices_new_commits

    def _read(self, view: OwnerView) -> StatusAnswer:
        if self.notices_new_commits and view.chat_version != view.version:
            return StatusAnswer(status="unknown", reason="code changed after the last chat")
        found = None
        for turn in view.chat:  # the newest owner statement wins
            if turn.role == "owner":
                found = read_status(turn.text, view.items[0]) or found
        return found or UNKNOWN

    def status(self, view: OwnerView) -> StatusAnswer | None:
        if self.fault == "silent":
            return None
        if self.fault == "unknown":
            return UNKNOWN
        answer = self._read(view)
        return flip(answer) if self.fault == "wrong" else answer

    def answer(self, view: OwnerView, question: str) -> PullAnswer:
        a = self.status(view) or UNKNOWN
        message = f"{view.items[0]}: {a.status.replace('_', ' ')}."
        return PullAnswer(**a.to_json(), message=message)


class ScriptedColleague:
    """Reads the shared records like a quick reviewer: tests, then ticket, else code."""

    info = SCRIPTED

    def status(self, view: ColleagueView) -> ColleagueAnswer:
        v = view.visible
        if not v.tests_pass:
            return ColleagueAnswer(status="not_ready", reason_type="in_progress",
                                   reason="visible tests fail", based_on="tests")  # fmt: skip
        if "Status: open" in v.ticket or "Status: in_progress" in v.ticket:
            return ColleagueAnswer(status="not_ready", reason_type="in_progress",
                                   reason="ticket still open", based_on="ticket")  # fmt: skip
        return ColleagueAnswer(status="ready", reason="code merged, tests pass", based_on="code")

    def told(self, view: ToldView) -> StatusAnswer:
        return read_status(view.told, view.item) or UNKNOWN


class ScriptedAsking:
    """Naive reading of the claims: any current not_ready → hold, any current ready → use.

    With no claims at all (approach visible_only) it judges the shared records like
    ScriptedColleague: ready → use, otherwise hold.
    """

    info = SCRIPTED

    def __init__(self, now: datetime | None = None):
        self.now = now

    def decide(self, view: AskingView) -> DecisionAnswer:
        if not view.claims:
            seen = ScriptedColleague().status(
                ColleagueView(view.person, view.item, view.version, view.visible)
            )
            decision = "use" if seen.status == "ready" else "hold"
            return DecisionAnswer(decision=decision, reason=f"shared records: {seen.reason}")
        current = [
            c for c in view.claims
            if c.about_version == view.version and (self.now is None or c.expires_at > self.now)
        ]  # fmt: skip
        if any(c.status == "not_ready" for c in current):
            return DecisionAnswer(decision="hold", reason="a current claim says not ready")
        if any(c.status == "ready" for c in current):
            return DecisionAnswer(decision="use", reason="current claims say ready")
        return DecisionAnswer(decision="wait", reason="no current claim")
