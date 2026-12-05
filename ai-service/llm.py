"""Multi-provider LLM access for the Quantify AI service.

The provider list comes from Settings → AI & Automation in the backend
(GET /api/v1/settings/ai/runtime, readable only by this service's identity).
Every provider speaks the OpenAI-compatible chat completions API, so cloud
vendors (OpenAI, Anthropic, Gemini, Z.AI, OpenRouter, Groq, DeepSeek) and
on-device runtimes (Ollama, LM Studio) share one code path.

Calls go to the primary provider and fall back to the second one on failure.
Until an administrator saves AI settings, the ZAI_* environment variables are
used so existing deployments keep working.
"""

from __future__ import annotations

import asyncio
import json
import os
import re
import time
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Optional

from openai import AsyncOpenAI

CONFIG_TTL_SECONDS = 30

FEATURES = ("insights", "forecasting", "churn", "briefing", "agent")


class AIUnavailable(Exception):
    """AI is switched off, the feature is disabled, or no provider is set up."""


@dataclass
class Provider:
    kind: str
    base_url: str
    model: str
    api_key: str = ""

    @property
    def label(self) -> str:
        return f"{self.kind}:{self.model}"


@dataclass
class RuntimeConfig:
    source: str  # "settings" | "environment"
    enabled: bool
    providers: list[Provider]
    features: dict[str, bool]
    temperature: float = 0.3
    timeout_seconds: int = 45
    wake_up_time: str = "07:00"
    timezone: str = "UTC"


@dataclass
class CallRecord:
    ok: bool
    provider: str
    latency_ms: int
    feature: str
    at: str
    error: str = ""
    fallback: bool = False  # answered by the fallback after the primary failed


@dataclass
class _State:
    config: Optional[RuntimeConfig] = None
    fetched_at: float = 0.0
    config_error: str = ""
    clients: dict[tuple, AsyncOpenAI] = field(default_factory=dict)
    last_call: Optional[CallRecord] = None
    lock: asyncio.Lock = field(default_factory=asyncio.Lock)


_state = _State()


def _environment_config() -> RuntimeConfig:
    key = os.getenv("ZAI_API_KEY", "")
    providers = []
    if key:
        providers.append(
            Provider(
                kind="zai",
                base_url=os.getenv("ZAI_BASE_URL", "https://api.z.ai/api/paas/v4/"),
                model=os.getenv("ZAI_MODEL", "glm-4.5-flash"),
                api_key=key,
            )
        )
    return RuntimeConfig(
        source="environment",
        enabled=bool(providers),
        providers=providers,
        features={f: True for f in FEATURES},
    )


def _parse_runtime(data: dict[str, Any]) -> RuntimeConfig:
    providers = [
        Provider(
            kind=p.get("kind", ""),
            base_url=p.get("baseUrl", ""),
            model=p.get("model", ""),
            # A Z.AI provider saved without its own key keeps using the
            # deployment's ZAI_API_KEY, so saving settings never breaks AI.
            api_key=p.get("apiKey", "") or (os.getenv("ZAI_API_KEY", "") if p.get("kind") == "zai" else ""),
        )
        for p in data.get("providers") or []
        if p.get("baseUrl") and p.get("model")
    ]
    feats = data.get("features") or {}
    return RuntimeConfig(
        source="settings",
        enabled=bool(data.get("enabled")),
        providers=providers,
        features={f: bool(feats.get(f, False)) for f in FEATURES},
        temperature=float(data.get("temperature", 0.3) or 0.0),
        timeout_seconds=int(data.get("timeoutSeconds", 45) or 45),
        wake_up_time=data.get("wakeUpTime") or "07:00",
        timezone=data.get("timezone") or "UTC",
    )


async def get_config(backend_client, force: bool = False) -> RuntimeConfig:
    """Return the cached runtime config, refreshing it every 30 seconds."""
    async with _state.lock:
        fresh = time.monotonic() - _state.fetched_at < CONFIG_TTL_SECONDS
        if _state.config and fresh and not force:
            return _state.config
        try:
            data = await backend_client.get_ai_runtime_config()
            cfg = _parse_runtime(data) if data.get("configured") else _environment_config()
            if not data.get("configured"):
                cfg.wake_up_time = data.get("wakeUpTime") or cfg.wake_up_time
                cfg.timezone = data.get("timezone") or cfg.timezone
            _state.config_error = ""
        except Exception as exc:  # backend down: keep the last good config
            _state.config_error = f"Could not load AI settings from backend: {exc}"
            cfg = _state.config or _environment_config()
        _state.config = cfg
        _state.fetched_at = time.monotonic()
        return cfg


def _client(provider: Provider, timeout: int) -> AsyncOpenAI:
    key = (provider.kind, provider.base_url, provider.api_key, timeout)
    client = _state.clients.get(key)
    if client is None:
        client = AsyncOpenAI(
            api_key=provider.api_key or "not-needed",  # local runtimes ignore it
            base_url=provider.base_url,
            timeout=timeout,
            max_retries=1,
        )
        _state.clients[key] = client
    return client


def _today_line() -> str:
    return "Today's date is " + datetime.now().strftime("%Y-%m-%d (%A)") + "."


def _with_date(messages: list[dict]) -> list[dict]:
    """Models do not know today's date; recency analysis needs it."""
    out = list(messages)
    if out and out[0].get("role") == "system":
        out[0] = {**out[0], "content": f"{out[0]['content']}\n{_today_line()}"}
    else:
        out.insert(0, {"role": "system", "content": _today_line()})
    return out


def _supports_json_mode(provider: Provider) -> bool:
    # Anthropic's compatibility layer and many local servers ignore or reject
    # response_format; for those we ask for JSON in the prompt and parse it.
    return provider.kind in {"openai", "zai", "gemini", "deepseek", "groq", "openrouter"}


async def chat(
    backend_client,
    messages: list[dict],
    *,
    feature: str,
    json_mode: bool = False,
    tools: Optional[list] = None,
    temperature: Optional[float] = None,
):
    """Run a chat completion on the primary provider, then the fallback.

    Returns (message, provider_label). Raises AIUnavailable when AI is off for
    this feature, or the last provider error when every provider fails.
    """
    cfg = await get_config(backend_client)
    if not cfg.enabled:
        raise AIUnavailable("AI is turned off in Settings")
    if feature != "selftest" and not cfg.features.get(feature, False):
        raise AIUnavailable(f"The '{feature}' AI feature is turned off in Settings")
    if not cfg.providers:
        raise AIUnavailable("No AI provider is configured")

    msgs = _with_date(messages)
    if json_mode:
        msgs[0] = {**msgs[0], "content": msgs[0]["content"] + "\nRespond with a single valid JSON object only."}

    last_error: Optional[Exception] = None
    for index, provider in enumerate(cfg.providers):
        kwargs: dict[str, Any] = {
            "model": provider.model,
            "messages": msgs,
            "temperature": cfg.temperature if temperature is None else temperature,
        }
        if tools:
            kwargs["tools"] = tools
            kwargs["tool_choice"] = "auto"
        if json_mode and _supports_json_mode(provider):
            kwargs["response_format"] = {"type": "json_object"}
        started = time.monotonic()
        try:
            response = await _client(provider, cfg.timeout_seconds).chat.completions.create(**kwargs)
            _record(True, provider, started, feature, str(last_error or ""), fallback=index > 0)
            return response.choices[0].message, provider.label
        except Exception as exc:
            last_error = exc
            _record(False, provider, started, feature, str(exc))
    raise last_error  # type: ignore[misc]


def _record(ok: bool, provider: Provider, started: float, feature: str, error: str = "", fallback: bool = False) -> None:
    _state.last_call = CallRecord(
        fallback=fallback,
        ok=ok,
        provider=provider.label,
        latency_ms=int((time.monotonic() - started) * 1000),
        feature=feature,
        at=datetime.now(timezone.utc).isoformat(timespec="seconds"),
        error=error[:300],
    )


_FENCE = re.compile(r"^```(?:json)?\s*|\s*```$", re.MULTILINE)


def parse_json(text: Optional[str]) -> dict:
    """Parse a JSON object from model output, tolerating code fences and prose."""
    if not text:
        raise ValueError("empty model response")
    cleaned = _FENCE.sub("", text.strip()).strip()
    try:
        return json.loads(cleaned)
    except json.JSONDecodeError:
        start, end = cleaned.find("{"), cleaned.rfind("}")
        if start != -1 and end > start:
            return json.loads(cleaned[start : end + 1])
        raise


def status() -> dict[str, Any]:
    cfg = _state.config
    last = _state.last_call
    return {
        "status": "ok",
        "source": cfg.source if cfg else None,
        "enabled": cfg.enabled if cfg else None,
        "providers": [{"kind": p.kind, "model": p.model} for p in (cfg.providers if cfg else [])],
        "features": cfg.features if cfg else {},
        "wakeUpTime": cfg.wake_up_time if cfg else None,
        "timezone": cfg.timezone if cfg else None,
        "configError": _state.config_error or None,
        # Providers that have a key in the service's environment file.
        "environmentKeys": ["zai"] if os.getenv("ZAI_API_KEY") else [],
        "lastCall": last.__dict__ if last else None,
    }


async def close() -> None:
    for client in _state.clients.values():
        await client.close()
    _state.clients.clear()
