"""Schema checks: examples and scenarios are valid, broken records are rejected.

The schemas in docs/schemas/ are shared contracts (see docs/decisions.md, D8).
The Pydantic models in privstatus.records must agree with them: every record here
is checked against both.
"""

import copy
import json
from pathlib import Path

import pydantic
import pytest
import yaml
from jsonschema import Draft202012Validator, FormatChecker
from referencing import Registry, Resource

from privstatus.paths import SCENARIOS_DIR, SCHEMAS_DIR
from privstatus.records import Claim, Decision, Record, Scenario

SCHEMAS = {p.name: json.loads(p.read_text()) for p in SCHEMAS_DIR.glob("*.schema.json")}
REGISTRY = Registry().with_resources(
    [(name, Resource.from_contents(s)) for name, s in SCHEMAS.items()]
)
EXAMPLES = SCHEMAS_DIR / "examples"
SCENARIO_FILES = sorted(SCENARIOS_DIR.glob("*.yaml"))


def validator(name: str) -> Draft202012Validator:
    return Draft202012Validator(SCHEMAS[name], registry=REGISTRY, format_checker=FormatChecker())


def errors(name: str, doc: dict) -> list[str]:
    return [f"{list(e.path)}: {e.message}" for e in validator(name).iter_errors(doc)]


MODELS: dict[str, type[Record]] = {
    "claim.schema.json": Claim,
    "decision.schema.json": Decision,
    "scenario.schema.json": Scenario,
}


def model_accepts(name: str, doc: dict) -> bool:
    try:
        MODELS[name].model_validate(doc)
    except pydantic.ValidationError:
        return False
    return True


def load(path: Path) -> dict:
    text = path.read_text()
    return json.loads(text) if path.suffix == ".json" else yaml.safe_load(text)


CLAIM = load(EXAMPLES / "claim.json")
DECISION = load(EXAMPLES / "decision.json")
SCENARIO = load(EXAMPLES / "scenario.yaml")


@pytest.mark.parametrize("name", sorted(SCHEMAS))
def test_schema_is_valid_json_schema(name):
    Draft202012Validator.check_schema(SCHEMAS[name])


@pytest.mark.parametrize(
    ("schema", "doc"),
    [
        ("claim.schema.json", CLAIM),
        ("decision.schema.json", DECISION),
        ("scenario.schema.json", SCENARIO),
    ],
)
def test_examples_are_valid(schema, doc):
    assert errors(schema, doc) == []
    assert model_accepts(schema, doc)


@pytest.mark.parametrize(
    ("schema", "doc"),
    [
        ("claim.schema.json", CLAIM),
        ("decision.schema.json", DECISION),
        ("scenario.schema.json", SCENARIO),
    ],
)
def test_models_round_trip(schema, doc):
    """Loading a record into its model and dumping it again gives a schema-valid record."""
    dumped = MODELS[schema].model_validate(doc).to_json()
    assert errors(schema, dumped) == []
    assert MODELS[schema].model_validate(dumped) == MODELS[schema].model_validate(doc)


def test_there_are_scenarios():
    assert SCENARIO_FILES, "no scenarios found in scenarios/"


@pytest.mark.parametrize("path", SCENARIO_FILES, ids=lambda p: p.name)
def test_scenario_is_valid(path):
    doc = load(path)
    assert errors("scenario.schema.json", doc) == []
    assert model_accepts("scenario.schema.json", doc)
    assert doc["id"] == path.stem, "scenario id must match the file name"


def test_scenario_ids_are_unique():
    ids = [load(p)["id"] for p in SCENARIO_FILES]
    assert len(ids) == len(set(ids))


def _set(**kw):
    return lambda d: d.update(kw)


def _pop(key):
    return lambda d: d.pop(key)


INVALID = [
    ("claim.schema.json", CLAIM, _pop("reason_type"), "not_ready without reason_type"),
    ("claim.schema.json", CLAIM, _set(status="ready"), "ready with reason_type"),
    ("claim.schema.json", CLAIM, _set(reason_type="whatever"), "unknown reason_type"),
    ("claim.schema.json", CLAIM, _set(based_on="claim"), "based_on claim, no derived_from"),
    ("claim.schema.json", CLAIM, _set(trigger="bogus"), "unknown trigger"),
    ("claim.schema.json", CLAIM, _set(chat="..."), "extra field (e.g. chat text)"),
    ("claim.schema.json", CLAIM, _set(item="refund_flow"), "item without kind"),
    ("claim.schema.json", CLAIM, _set(expires_at="next week"), "bad date-time"),
    ("decision.schema.json", DECISION, _pop("rule"), "protocol without rule"),
    ("decision.schema.json", DECISION, _set(approach="board"), "board with rule"),
    ("decision.schema.json", DECISION, _set(assistant={"kind": "llm"}), "llm without model"),
    ("decision.schema.json", DECISION, _set(true_status="ready"), "true_status in decision"),
    (
        "scenario.schema.json",
        SCENARIO,
        lambda d: d["true_status"].update(status="unknown"),
        "true status unknown",
    ),
    ("scenario.schema.json", SCENARIO, _set(kind="spread"), "spread without others_know"),
    ("scenario.schema.json", SCENARIO, _set(secret="x"), "extra field in scenario"),
    ("scenario.schema.json", SCENARIO, _set(other_assistants=["carol"]), "copying, 1 assistant"),
    (
        "scenario.schema.json",
        SCENARIO,
        lambda d: d["faults"].append({"type": "copied_claim", "by": ["x"]}),
        "copied_claim without from",
    ),
]


@pytest.mark.parametrize(
    ("schema", "base", "mutate"),
    [case[:3] for case in INVALID],
    ids=[case[3] for case in INVALID],
)
def test_invalid_records_are_rejected(schema, base, mutate):
    doc = copy.deepcopy(base)
    mutate(doc)
    assert errors(schema, doc), "schema accepted an invalid record"
    assert not model_accepts(schema, doc), "Pydantic model accepted an invalid record"
