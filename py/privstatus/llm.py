"""LLM calls: one prompt in, one validated JSON answer out.

    llm = ApiLLM("some/model-id")
    answer, call = llm.ask(system, user, StatusAnswer)

- The answer schema is sent as response_format and repeated in the prompt, since
  not every model enforces it. The reply is validated with Pydantic; if it is
  invalid, the model gets the error and one more try.
- Where a call goes: through OpenRouter (D14), except model ids starting with
  "deepseek-api/", which go straight to DeepSeek's own API and are billed to
  our DeepSeek account (D23).
- Free models only (D22): a model id must end in ":free" unless the run's
  config sets allow_paid. Rate-limited calls (429) are retried with backoff.
- Every call returns a CallRecord: the exact model id and provider that
  answered, tokens and cost (OpenRouter reports cost; DeepSeek doesn't, so
  direct calls record cost_usd as None).
- Answers are cached on disk, keyed by everything that goes into the call
  (including `repeat`, so repeats are separate samples). Reruns are free and
  give the same records.

Tests use FakeLLM; they never call a real model.
"""

import hashlib
import json
import os
from collections.abc import Callable
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any, Protocol

import pydantic

from privstatus.paths import REPO_ROOT, RESULTS_DIR

BASE_URL = "https://openrouter.ai/api/v1"
FREE_SUFFIX = ":free"  # OpenRouter's free variant of a model (D22)
MAX_RETRIES = 6  # free models are rate-limited per minute; the SDK backs off between tries
CACHE_DIR = RESULTS_DIR / "llm-cache"


@dataclass(frozen=True)
class Api:
    """Where calls for a model id go."""

    name: str
    base_url: str
    key_env: str
    prefix: str = ""  # model ids with this prefix use this API; it's removed before the call


OPENROUTER = Api("OpenRouter", BASE_URL, "OPENROUTER_API_KEY")
DEEPSEEK = Api("DeepSeek", "https://api.deepseek.com", "DEEPSEEK_API_KEY", "deepseek-api/")  # D23


def api_for(model: str) -> Api:
    return DEEPSEEK if model.startswith(DEEPSEEK.prefix) else OPENROUTER


@dataclass(frozen=True)
class CallRecord:
    """What one ask() did. Written next to every run's results."""

    key: str  # cache key (hash of the request)
    model_requested: str
    model: str  # exact model id the API reports
    provider: str  # host that served it
    temperature: float
    repeat: int
    attempts: int
    cached: bool
    input_tokens: int
    output_tokens: int
    cost_usd: float | None  # None: the API doesn't report cost (DeepSeek direct, D23)

    def to_json(self) -> dict[str, Any]:
        return asdict(self)


class LLM(Protocol):
    model: str

    def ask[T: pydantic.BaseModel](
        self, system: str, user: str, schema: type[T], repeat: int = 0
    ) -> tuple[T, CallRecord]: ...


class PaidModel(ValueError):
    """A paid model was requested without allow_paid (D22)."""


def check_free(model: str, allow_paid: bool = False) -> None:
    if not allow_paid and not model.endswith(FREE_SUFFIX):
        raise PaidModel(
            f"{model!r} is not a free model. Use its {FREE_SUFFIX!r} variant, "
            "or set allow_paid in the config (D22)."
        )


class InvalidAnswer(Exception):
    """The model's reply didn't match the schema, twice."""


def load_env(path: Path = REPO_ROOT / ".env") -> None:
    """Read KEY=VALUE lines from .env into os.environ (without overriding)."""
    if not path.exists():
        return
    for line in path.read_text().splitlines():
        line = line.strip()
        if line and not line.startswith("#") and "=" in line:
            key, value = line.split("=", 1)
            os.environ.setdefault(key.strip(), value.strip())


def schema_prompt(schema: type[pydantic.BaseModel]) -> str:
    return (
        "Answer with one JSON object only, no other text, matching this JSON schema:\n"
        + json.dumps(schema.model_json_schema())
    )


class ApiLLM:
    def __init__(
        self,
        model: str,
        temperature: float = 0.0,
        max_tokens: int = 1500,  # room for reasoning models' hidden thinking (D22)
        providers: list[str] | None = None,  # pin hosts for final runs (D14)
        allow_paid: bool = False,  # D22: free models only unless set
        cache_dir: Path = CACHE_DIR,
        client: Any = None,  # an openai.OpenAI; injected in tests
    ):
        check_free(model, allow_paid)
        self.model = model
        self.api = api_for(model)
        self.temperature = temperature
        self.max_tokens = max_tokens
        self.providers = providers
        self.cache_dir = cache_dir
        self._client = client

    @property
    def client(self) -> Any:
        if self._client is None:
            import openai

            load_env()
            key = os.environ.get(self.api.key_env)
            if not key:
                raise RuntimeError(
                    f"{self.api.key_env} is not set (put it in .env, see .env.example)"
                )
            self._client = openai.OpenAI(
                api_key=key, base_url=self.api.base_url, max_retries=MAX_RETRIES
            )
        return self._client

    def ask[T: pydantic.BaseModel](
        self, system: str, user: str, schema: type[T], repeat: int = 0
    ) -> tuple[T, CallRecord]:
        request = {
            "model": self.model,
            "temperature": self.temperature,
            "max_tokens": self.max_tokens,
            "providers": self.providers,
            "system": system,
            "user": user,
            "schema": schema.model_json_schema(),
            "repeat": repeat,
        }
        key = hashlib.sha256(json.dumps(request, sort_keys=True).encode()).hexdigest()[:24]
        path = self.cache_dir / f"{key}.json"
        if path.exists():
            hit = json.loads(path.read_text())
            record = CallRecord(**hit["record"] | {"cached": True})
            return schema.model_validate(hit["answer"]), record

        messages = [
            {"role": "system", "content": system + "\n\n" + schema_prompt(schema)},
            {"role": "user", "content": user},
        ]
        usage = {"input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0}
        for attempt in (1, 2):
            reply = self._create(messages, schema)
            for k, v in _usage(reply).items():
                usage[k] += v
            text = reply.choices[0].message.content or ""
            try:
                answer = schema.model_validate_json(_strip_fences(text))
                break
            except pydantic.ValidationError as e:
                if attempt == 2:
                    raise InvalidAnswer(f"{self.model}: {e}") from e
                messages += [
                    {"role": "assistant", "content": text},
                    {"role": "user", "content": f"That answer was invalid:\n{e}\nTry again."},
                ]

        record = CallRecord(
            key=key,
            model_requested=self.model,
            model=reply.model or self.model,
            provider=str(getattr(reply, "provider", None) or self.api.name),
            temperature=self.temperature,
            repeat=repeat,
            attempts=attempt,
            cached=False,
            **usage | ({"cost_usd": None} if self.api is DEEPSEEK else {}),
        )
        self.cache_dir.mkdir(parents=True, exist_ok=True)
        path.write_text(
            json.dumps(
                {
                    "request": request,
                    "answer": answer.model_dump(mode="json"),
                    "raw": text,
                    "record": record.to_json(),
                },
                indent=2,
            )
        )
        return answer, record

    def _create(self, messages: list[dict], schema: type[pydantic.BaseModel]) -> Any:
        if self.api is DEEPSEEK:
            # DeepSeek's API takes plain JSON mode only; the schema is in the prompt
            # and the answer is validated as usual. No OpenRouter routing options.
            return self.client.chat.completions.create(
                model=self.model.removeprefix(DEEPSEEK.prefix),
                messages=messages,
                temperature=self.temperature,
                max_tokens=self.max_tokens,
                response_format={"type": "json_object"},
            )
        extra: dict[str, Any] = {"usage": {"include": True}}
        if self.providers:
            extra["provider"] = {"order": self.providers, "allow_fallbacks": False}
        return self.client.chat.completions.create(
            model=self.model,
            messages=messages,
            temperature=self.temperature,
            max_tokens=self.max_tokens,
            response_format={
                "type": "json_schema",
                "json_schema": {"name": schema.__name__, "schema": schema.model_json_schema()},
            },
            extra_body=extra,
        )


def _usage(reply: Any) -> dict[str, Any]:
    u = getattr(reply, "usage", None)
    if u is None:
        return {"input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0}
    return {
        "input_tokens": getattr(u, "prompt_tokens", 0) or 0,
        "output_tokens": getattr(u, "completion_tokens", 0) or 0,
        "cost_usd": float(getattr(u, "cost", 0) or 0),
    }


def _strip_fences(text: str) -> str:
    """Some models wrap JSON in ```json fences despite being told not to."""
    text = text.strip()
    if text.startswith("```"):
        text = text.split("\n", 1)[1] if "\n" in text else ""
        text = text.rsplit("```", 1)[0]
    return text.strip()


class FakeLLM:
    """For tests: answers come from a function (system, user, schema) → dict."""

    def __init__(self, respond: Callable[[str, str, type], dict], model: str = "fake/model"):
        self.respond = respond
        self.model = model
        self.prompts: list[tuple[str, str]] = []

    def ask[T: pydantic.BaseModel](
        self, system: str, user: str, schema: type[T], repeat: int = 0
    ) -> tuple[T, CallRecord]:
        self.prompts.append((system, user))
        answer = schema.model_validate(self.respond(system, user, schema))
        record = CallRecord(
            "fake", self.model, self.model, "fake", 0.0, repeat, 1, False, 0, 0, 0.0
        )
        return answer, record
