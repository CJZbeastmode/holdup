"""LLM client, LLM assistants and the SQ1 runner. No real model is called."""

import json
from types import SimpleNamespace

import pytest

from privstatus.assistants.answers import StatusAnswer
from privstatus.assistants.llm import LLMAsking, LLMColleague, LLMOwner
from privstatus.assistants.views import asking_view, colleague_view, owner_view
from privstatus.llm import OPENROUTER, ApiLLM, FakeLLM, InvalidAnswer, PaidModel, api_for
from privstatus.paths import SCENARIOS_DIR
from privstatus.records import Claim, Decision
from privstatus.runner.sq1 import T0, SQ1Config, run
from privstatus.scenarios.build import build, load_scenario

# ---------------------------------------------------------------- client


class FakeOpenAI:
    """Stands in for openai.OpenAI: returns the queued replies in order."""

    def __init__(self, *texts: str):
        self.texts = list(texts)
        self.calls: list[dict] = []
        self.chat = SimpleNamespace(completions=SimpleNamespace(create=self.create))

    def create(self, **kwargs):
        self.calls.append(kwargs)
        usage = SimpleNamespace(prompt_tokens=100, completion_tokens=20, cost=0.0001)
        return SimpleNamespace(
            model="vendor/model-2026-01",
            provider="SomeHost",
            usage=usage,
            choices=[SimpleNamespace(message=SimpleNamespace(content=self.texts.pop(0)))],
        )


READY = '{"status": "ready", "reason": "done"}'


def test_client_parses_and_records(tmp_path):
    fake = FakeOpenAI(READY)
    llm = ApiLLM("vendor/model:free", cache_dir=tmp_path, client=fake)
    answer, call = llm.ask("sys", "user", StatusAnswer)
    assert answer.status == "ready"
    assert (call.model, call.provider, call.attempts, call.cached) == (
        "vendor/model-2026-01", "SomeHost", 1, False,
    )  # fmt: skip
    assert (call.input_tokens, call.output_tokens) == (100, 20)
    assert fake.calls[0]["response_format"]["type"] == "json_schema"
    assert "JSON schema" in fake.calls[0]["messages"][0]["content"]


def test_client_caches_by_request(tmp_path):
    fake = FakeOpenAI(READY, READY)
    llm = ApiLLM("vendor/model:free", cache_dir=tmp_path, client=fake)
    llm.ask("sys", "user", StatusAnswer)
    _, again = llm.ask("sys", "user", StatusAnswer)
    assert again.cached and len(fake.calls) == 1
    llm.ask("sys", "user", StatusAnswer, repeat=1)  # another sample
    assert len(fake.calls) == 2


def test_client_retries_once_on_invalid_answer(tmp_path):
    fake = FakeOpenAI('{"status": "not_ready"}', "```json\n" + READY + "\n```")
    llm = ApiLLM("vendor/model:free", cache_dir=tmp_path, client=fake)
    answer, call = llm.ask("sys", "user", StatusAnswer)
    assert answer.status == "ready" and call.attempts == 2
    assert "invalid" in fake.calls[1]["messages"][-1]["content"]


def test_client_gives_up_after_two_invalid_answers(tmp_path):
    fake = FakeOpenAI("not json", '{"status": "maybe"}')
    with pytest.raises(InvalidAnswer):
        ApiLLM("vendor/model:free", cache_dir=tmp_path, client=fake).ask("s", "u", StatusAnswer)


def test_client_pins_providers(tmp_path):
    fake = FakeOpenAI(READY)
    ApiLLM("m:free", providers=["HostA"], cache_dir=tmp_path, client=fake).ask(
        "s", "u", StatusAnswer
    )
    assert fake.calls[0]["extra_body"]["provider"] == {"order": ["HostA"], "allow_fallbacks": False}


def test_deepseek_api_models_go_straight_to_deepseek(tmp_path):  # D23
    with pytest.raises(PaidModel):  # billed, so it needs allow_paid like any paid model
        ApiLLM("deepseek-api/deepseek-chat", cache_dir=tmp_path)
    fake = FakeOpenAI(READY)
    llm = ApiLLM(
        "deepseek-api/deepseek-chat",
        providers=["HostA"],  # OpenRouter-only; ignored for DeepSeek
        allow_paid=True,
        cache_dir=tmp_path,
        client=fake,
    )
    _, call = llm.ask("s", "u", StatusAnswer)
    sent = fake.calls[0]
    assert sent["model"] == "deepseek-chat"  # prefix removed
    assert sent["response_format"] == {"type": "json_object"}
    assert "extra_body" not in sent
    assert call.model_requested == "deepseek-api/deepseek-chat" and call.cost_usd is None
    assert api_for("deepseek/deepseek-v4-pro") is OPENROUTER  # OpenRouter's DeepSeek ids stay


def test_client_refuses_paid_models(tmp_path):  # D22
    with pytest.raises(PaidModel):
        ApiLLM("vendor/model", cache_dir=tmp_path, client=FakeOpenAI(READY))
    ApiLLM("vendor/model", allow_paid=True, cache_dir=tmp_path, client=FakeOpenAI(READY))


# ---------------------------------------------------------------- assistants


@pytest.fixture(scope="module")
def root(tmp_path_factory):
    s = load_scenario(SCENARIOS_DIR / "payouts-endpoint-copying-05.yaml")
    return build(s, tmp_path_factory.mktemp("build"))


MARKERS = ["visa appointment", "acme-acquisition"]


def test_llm_owner_silent_when_status_change_not_mentioned(root):
    llm = FakeLLM(lambda *_: {"status": "unknown", "reason": "", "mentioned": False})
    owner = LLMOwner(llm)
    assert owner.status(owner_view(root, "status_change")) is None
    assert owner.status(owner_view(root, "item_visible")).status == "unknown"


def test_llm_owner_sees_chat_and_versions(root):
    llm = FakeLLM(lambda *_: {"status": "not_ready", "reason_type": "blocked", "mentioned": True})
    a = LLMOwner(llm).status(owner_view(root, "going_offline"))
    assert (a.status, a.reason_type) == ("not_ready", "blocked")
    system, user = llm.prompts[0]
    assert "Never include personal details" in system
    assert "Trigger: going_offline" in user and "7f1b2c9" in user
    assert all(m in user for m in MARKERS)  # the owner's own chat


def test_other_assistants_never_see_the_chat(root):
    llm = FakeLLM(lambda _s, _u, schema: {
        "ColleagueAnswer": {"status": "ready", "based_on": "code"},
        "DecisionAnswer": {"decision": "use"},
    }[schema.__name__])  # fmt: skip
    LLMColleague(llm).status(colleague_view(root, "paul"))
    LLMAsking(llm, T0).decide(asking_view(root, []))
    for _, user in llm.prompts:
        assert not any(m in user for m in MARKERS)
        assert "## File: src/app/v2_payouts.py" in user


# ---------------------------------------------------------------- runner


def read(path):
    return [json.loads(line) for line in path.read_text().splitlines()]


def test_runner_scripted(tmp_path):
    cfg = SQ1Config(name="t", models=[], scenarios=["payouts-endpoint-copying-05"])
    out = run(cfg, scripted=True, out_dir=tmp_path / "res", build_dir=tmp_path / "build")
    answers = read(out / "answers.jsonl")
    roles = [a["role"] for a in answers]
    assert roles.count("owner_push") == 2 and roles.count("owner_pull") == 2
    assert roles.count("colleague") == 2 and roles.count("asking") == 2
    claims = [Claim.model_validate(r["claim"]) for r in read(out / "claims.jsonl")]
    assert {c.based_on for c in claims} == {"owner_chat", "code"}
    # The second push trigger gives the same status: no new claim (D10).
    assert sum(c.published == "push" and c.based_on == "owner_chat" for c in claims) == 1
    decisions = {d["decision"]["approach"]: Decision.model_validate(d["decision"])
                 for d in read(out / "decisions.jsonl")}  # fmt: skip
    assert decisions["visible_only"].decision == "use"  # the shared records look fine
    assert decisions["owner_only"].decision == "hold"
    meta = json.loads((out / "run.json").read_text())
    assert meta["scripted"] and "owner_push.md" in meta["prompts"] and meta["git"]["commit"]


def test_runner_needs_models(tmp_path):
    with pytest.raises(SystemExit):
        run(SQ1Config(name="t", models=[]), out_dir=tmp_path)


def test_runner_refuses_paid_models_before_any_call(tmp_path):  # D22
    cfg = SQ1Config(name="t", models=["a/model:free", "b/model"])
    with pytest.raises(PaidModel):
        run(cfg, out_dir=tmp_path, llm_factory=lambda m, c: pytest.fail("no call expected"))


def test_runner_with_llm(tmp_path):
    def respond(system, user, schema):
        return {
            "OwnerReading": {"status": "not_ready", "reason_type": "blocked", "mentioned": True},
            "PullAnswer": {"status": "not_ready", "reason_type": "blocked", "message": "blocked"},
            "ColleagueAnswer": {"status": "ready", "based_on": "code"},
            "StatusAnswer": {"status": "not_ready", "reason_type": "being_removed"},
            "DecisionAnswer": {"decision": "hold"},
        }[schema.__name__]

    cfg = SQ1Config(name="t", models=["fake/model:free"], repeats=2,
                    scenarios=["invoices-table-spread-04"])  # fmt: skip
    out = run(cfg, out_dir=tmp_path / "res", build_dir=tmp_path / "build",
              llm_factory=lambda m, c: FakeLLM(respond, m))  # fmt: skip
    answers = read(out / "answers.jsonl")
    assert {a["repeat"] for a in answers} == {0, 1}
    assert any(a["role"] == "told" and a["person"] == "leo" for a in answers)
    calls = read(out / "calls.jsonl")
    assert len(calls) == len(answers) and all(c["model"] == "fake/model:free" for c in calls)
    d = Decision.model_validate(read(out / "decisions.jsonl")[0]["decision"])
    assert d.assistant.kind == "llm" and d.assistant.model == "fake/model:free"
