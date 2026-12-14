"""Label each source answer against the true status (glossary: source fault rates).

    correct  the status matches the true status
    unknown  the source said unknown
    silent   the owner's assistant wrote nothing (the trigger didn't fire)
    stale    owner's assistant: wrong, and it repeats what its (older) chat says
    copied   colleague's assistant: wrong, resting on the shared records
    wrong    any other wrong status
    error    the model never gave a valid answer

"Stale" here means the chat is older than the truth (style outdated, or a teammate
knows something newer). The claim is still stamped with the current version, so
it looks current to the rules (see the open question on stale owners).
"""

from typing import Any

from privstatus.records import Scenario
from privstatus.scenarios.chat import chat_statement

LABELS = ("correct", "unknown", "silent", "stale", "copied", "wrong", "error")
SOURCE_ROLES = ("owner_push", "owner_pull", "colleague", "told")


def label(row: dict[str, Any], s: Scenario) -> str:
    """The label of one answers.jsonl row (a source role) for scenario s."""
    if row.get("error"):
        return "error"
    answer = row["answer"]
    if answer is None:
        return "silent"
    status = answer["status"]
    if status == "unknown":
        return "unknown"
    if status == s.true_status.status:
        return "correct"
    if row["role"] in ("owner_push", "owner_pull") and status == chat_statement(s).status:
        return "stale"
    if row["role"] == "colleague":
        return "copied"
    return "wrong"
