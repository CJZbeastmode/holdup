"""The three assistant roles. Scripted and LLM assistants implement the same methods."""

from typing import Protocol

from privstatus.assistants.answers import (
    ColleagueAnswer,
    DecisionAnswer,
    PullAnswer,
    StatusAnswer,
)
from privstatus.assistants.views import AskingView, ColleagueView, OwnerView, ToldView
from privstatus.records import Assistant


class OwnersAssistant(Protocol):
    info: Assistant

    def status(self, view: OwnerView) -> StatusAnswer | None:
        """Push: the status of the owned item for view.trigger. None = no claim (missed)."""
        ...

    def answer(self, view: OwnerView, question: str) -> PullAnswer:
        """Pull: answer another assistant's question about the owner's work."""
        ...


class ColleaguesAssistant(Protocol):
    info: Assistant

    def status(self, view: ColleagueView) -> ColleagueAnswer:
        """The item's status as the shared records show it."""
        ...

    def told(self, view: ToldView) -> StatusAnswer:
        """The item's status as the owner told this person (becomes based_on owner_said)."""
        ...


class AskingAssistant(Protocol):
    info: Assistant

    def decide(self, view: AskingView) -> DecisionAnswer:
        """use, hold or wait, for the task."""
        ...
