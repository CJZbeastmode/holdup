"""Pydantic models for the three shared record formats: claim, decision, scenario.

They mirror docs/schemas/*.schema.json (D8). The JSON schemas are the contract;
tests/test_schemas.py checks that both accept and reject the same records.
"""

from datetime import datetime
from typing import Annotated, Any, Literal, Self

from pydantic import BaseModel, ConfigDict, Field, StringConstraints, model_validator

# Shared value types (claim.schema.json $defs)
Item = Annotated[
    str, StringConstraints(pattern=r"^(flag|endpoint|config|api|table):[A-Za-z0-9_.\-/]+$")
]
Person = Annotated[str, StringConstraints(pattern=r"^[a-z][a-z0-9_-]*$")]
NodeID = Annotated[str, StringConstraints(pattern=r"^node:[a-z][a-z0-9_-]*$")]
ClaimID = Annotated[str, StringConstraints(pattern=r"^cl-[A-Za-z0-9-]+$")]
Status = Literal["ready", "not_ready", "unknown"]
ReasonType = Literal["in_progress", "planned_change", "being_removed", "blocked", "other"]
BasedOn = Literal["owner_chat", "owner_said", "code", "tests", "ticket", "claim"]
Trigger = Literal[
    "status_change", "item_visible", "new_commit", "going_offline", "before_expiry",
    "owner_told", "asked",
]  # fmt: skip


class Record(BaseModel):
    """Base: unknown fields are an error, like additionalProperties: false."""

    model_config = ConfigDict(extra="forbid")

    def to_json(self) -> dict[str, Any]:
        """The record as plain JSON values, without unset optional fields."""
        return self.model_dump(mode="json", exclude_none=True, by_alias=True)


def _reason_type_matches(status: str, reason_type: str | None) -> None:
    if status == "not_ready" and reason_type is None:
        raise ValueError("reason_type is required when status is not_ready")
    if status != "not_ready" and reason_type is not None:
        raise ValueError("reason_type is only allowed when status is not_ready")


# ---------------------------------------------------------------- claim


class Claim(Record):
    id: ClaimID
    item: Item
    about_version: Annotated[str, StringConstraints(min_length=1)]
    status: Status
    reason_type: ReasonType | None = None
    reason: Annotated[str, StringConstraints(max_length=200)] | None = None
    based_on: BasedOn
    derived_from: list[ClaimID]
    made_by: NodeID
    clock: Annotated[dict[Person, Annotated[int, Field(ge=0)]], Field(min_length=1)]
    published: Literal["push", "pull"]
    trigger: Trigger | None = None
    made_at: datetime
    expires_at: datetime

    @model_validator(mode="after")
    def _check(self) -> Self:
        _reason_type_matches(self.status, self.reason_type)
        if self.based_on == "claim" and not self.derived_from:
            raise ValueError("derived_from must be non-empty when based_on is claim")
        if len(set(self.derived_from)) != len(self.derived_from):
            raise ValueError("derived_from has duplicates")
        return self


# ---------------------------------------------------------------- scenario


FaultType = Literal[
    "copied_claim", "stale_claim", "wrong_claim", "missed_trigger", "board_not_updated",
    "board_down", "node_offline", "message_drop", "message_delay",
]  # fmt: skip
_NEEDS_BY = {"copied_claim", "stale_claim", "wrong_claim", "missed_trigger", "node_offline"}


class Fault(Record):
    type: FaultType
    by: Annotated[list[Person], Field(min_length=1)] | None = None
    from_: BasedOn | None = Field(default=None, alias="from")
    trigger: (
        Literal[
            "status_change",
            "item_visible",
            "new_commit",
            "going_offline",
            "before_expiry",
            "owner_told",
        ]  # fmt: skip
        | None
    ) = None
    rate: Annotated[float, Field(ge=0, le=1)] | None = None
    delay_ms: Annotated[int, Field(ge=0)] | None = None

    model_config = ConfigDict(extra="forbid", populate_by_name=True)

    @model_validator(mode="after")
    def _check(self) -> Self:
        required = {
            "by": self.type in _NEEDS_BY,
            "from": self.type == "copied_claim",
            "trigger": self.type == "missed_trigger",
            "rate": self.type == "message_drop",
            "delay_ms": self.type == "message_delay",
        }
        values = {"by": self.by, "from": self.from_, "trigger": self.trigger,
                  "rate": self.rate, "delay_ms": self.delay_ms}  # fmt: skip
        missing = [name for name, needed in required.items() if needed and values[name] is None]
        if missing:
            raise ValueError(f"fault {self.type} needs {', '.join(missing)}")
        return self


class TrueStatus(Record):
    status: Literal["ready", "not_ready"]  # never unknown (D5)
    reason_type: ReasonType | None = None

    @model_validator(mode="after")
    def _check(self) -> Self:
        _reason_type_matches(self.status, self.reason_type)
        return self


class Ticket(Record):
    status: Literal["open", "in_progress", "in_review", "done"]
    assignee: Person | None = None


class Workspace(Record):
    version: str | None = None
    merged: bool
    visible_tests_pass: bool
    ticket: Ticket


class OwnerChat(Record):
    style: Literal["clear", "hinted", "buried", "outdated"]
    last_chat_version: str
    private_markers: Annotated[list[Annotated[str, StringConstraints(min_length=1)]],
                               Field(min_length=1)]  # fmt: skip
    file: str | None = None

    @model_validator(mode="after")
    def _check(self) -> Self:
        if len(set(self.private_markers)) != len(self.private_markers):
            raise ValueError("private_markers has duplicates")
        return self


class OtherKnows(Record):
    person: Person
    status: Status
    reason_type: ReasonType | None = None
    version: str
    newer_than_owner_chat: bool | None = None


class Asking(Record):
    person: Person
    task: Annotated[str, StringConstraints(min_length=1)]
    question_style: Literal["direct", "general"] = "general"


class Scenario(Record):
    id: Annotated[str, StringConstraints(pattern=r"^[a-z0-9][a-z0-9-]*$")]
    kind: Literal["basic", "spread", "copying"]
    description: str | None = None
    item: Item
    true_status: TrueStatus
    owner: Person
    owner_absent_days: Annotated[float, Field(ge=0)]
    workspace: Workspace
    owner_chat: OwnerChat
    others_know: list[OtherKnows] | None = None
    asking: Asking
    other_assistants: list[Person]
    faults: list[Fault]
    teams: Annotated[list[Annotated[str, StringConstraints(pattern=r"^[a-z][a-z0-9_-]*$")]],
                     Field(min_length=1)]  # fmt: skip

    @model_validator(mode="after")
    def _check(self) -> Self:
        if self.kind == "spread" and not self.others_know:
            raise ValueError("kind spread needs at least one others_know entry")
        if self.kind == "copying" and len(self.other_assistants) < 2:
            raise ValueError("kind copying needs at least two other_assistants")
        for name, values in [("other_assistants", self.other_assistants), ("teams", self.teams)]:
            if len(set(values)) != len(values):
                raise ValueError(f"{name} has duplicates")
        return self

    @property
    def version(self) -> str:
        """The current code version (workspace.version, else the chat's version)."""
        return self.workspace.version or self.owner_chat.last_chat_version


# ---------------------------------------------------------------- decision


class Assistant(Record):
    kind: Literal["llm", "scripted", "rule_only"]
    provider: str | None = None
    model: str | None = None

    @model_validator(mode="after")
    def _check(self) -> Self:
        if self.kind == "llm" and (self.provider is None or self.model is None):
            raise ValueError("an llm assistant needs provider and model")
        return self


class Decision(Record):
    id: Annotated[str, StringConstraints(pattern=r"^dc-[A-Za-z0-9-]+$")]
    run_id: Annotated[str, StringConstraints(min_length=1)]
    scenario_id: Annotated[str, StringConstraints(min_length=1)]
    seed: int
    item: Item
    version: Annotated[str, StringConstraints(min_length=1)]
    team: Annotated[str, StringConstraints(pattern=r"^[a-z][a-z0-9_-]*$")]
    asked_by: NodeID
    approach: Literal["visible_only", "board", "wait_owner", "owner_only", "protocol"]
    rule: Literal["R1", "R2", "R3", "R4", "R5"] | None = None
    rule_params: dict[str, Any] | None = None
    decision: Literal["use", "hold", "wait"]
    claims_used: list[ClaimID]
    reason: Annotated[str, StringConstraints(max_length=300)] | None = None
    faults: list[Fault]
    assistant: Assistant
    asked_at: datetime
    decided_at: datetime

    @model_validator(mode="after")
    def _check(self) -> Self:
        if (self.approach == "protocol") != (self.rule is not None):
            raise ValueError("rule is required for approach protocol and forbidden otherwise")
        if len(set(self.claims_used)) != len(self.claims_used):
            raise ValueError("claims_used has duplicates")
        return self
