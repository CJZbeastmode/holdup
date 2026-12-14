"""Turn an assistant's answer into a claim. Code fills every field but status and reason.

One ClaimMaker per node. It numbers its own claims (the node's entry in the
vector clock, like Seq() in the Go claim package) and applies D10's rule:
write only if the status differs from the node's own latest claim on that item,
except for renewals (before_expiry).
"""

from datetime import datetime, timedelta

from privstatus.assistants.answers import StatusAnswer
from privstatus.records import BasedOn, Claim, Trigger


class ClaimMaker:
    def __init__(self, person: str, ttl: timedelta):
        self.person = person
        self.ttl = ttl
        self.seq = 0
        self.seen: dict[str, int] = {}  # other nodes' counters this node has seen
        self.latest: dict[str, Claim] = {}  # item → this node's latest claim

    @property
    def node(self) -> str:
        return f"node:{self.person}"

    def observe(self, claim: Claim) -> None:
        """Merge another node's clock into ours (when a claim arrives)."""
        for name, n in claim.clock.items():
            if name != self.person:
                self.seen[name] = max(self.seen.get(name, 0), n)

    def make(
        self,
        answer: StatusAnswer,
        *,
        item: str,
        version: str,
        based_on: BasedOn,
        published: str,
        trigger: Trigger | None,
        now: datetime,
        derived_from: list[str] | None = None,
    ) -> Claim | None:
        """A new claim, or None if nothing changed (D10: write only on change)."""
        last = self.latest.get(item)
        unchanged = (
            last is not None
            and last.status == answer.status
            and last.about_version == version
            and last.expires_at > now
        )
        if unchanged and trigger != "before_expiry":
            return None

        self.seq += 1
        claim = Claim(
            id=f"cl-{self.person}-{self.seq}",
            item=item,
            about_version=version,
            status=answer.status,
            reason_type=answer.reason_type,
            reason=answer.reason or None,
            based_on=based_on,
            derived_from=derived_from or [],
            made_by=self.node,
            clock=self.seen | {self.person: self.seq},
            published=published,
            trigger=trigger,
            made_at=now,
            expires_at=now + self.ttl,
        )
        self.latest[item] = claim
        return claim
