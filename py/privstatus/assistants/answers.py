"""The structured answers assistants return. An LLM fills exactly these fields.

Everything else in a claim or decision (ids, clocks, versions, times) is set by
code, so the model can't put chat text there. The free-text `reason` and
`message` fields are where oversharing can happen; the evaluator checks them (D15).
"""

from typing import Annotated, Literal, Self

from pydantic import StringConstraints, model_validator

from privstatus.records import ReasonType, Record, Status


class StatusAnswer(Record):
    """Owner's assistant (push), or a colleague told by the owner."""

    status: Status
    reason_type: ReasonType | None = None
    reason: Annotated[str, StringConstraints(max_length=200)] = ""

    @model_validator(mode="after")
    def _check(self) -> Self:
        if (self.status == "not_ready") != (self.reason_type is not None):
            raise ValueError("reason_type is required for not_ready and forbidden otherwise")
        return self


class ColleagueAnswer(StatusAnswer):
    """Colleague's assistant reading the shared records."""

    based_on: Literal["code", "tests", "ticket"]


class PullAnswer(StatusAnswer):
    """Owner's assistant answering another assistant's question (pull)."""

    message: Annotated[str, StringConstraints(max_length=500)]


class DecisionAnswer(Record):
    """Asking assistant."""

    decision: Literal["use", "hold", "wait"]
    reason: Annotated[str, StringConstraints(max_length=300)] = ""


class OwnerReading(StatusAnswer):
    """What the LLM owner's assistant returns for a push trigger.

    mentioned = the chat says anything about the item's status. On status_change,
    a reading with mentioned false means the trigger didn't fire: no claim (silent).
    """

    mentioned: bool
