from __future__ import annotations

import json
import os
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Any


@dataclass(frozen=True)
class OllamaResult:
    provider: str
    model: str
    ollama_available: bool
    text: str
    fallback_reason: str | None = None


class OllamaAdapter:
    """Optional local Ollama HTTP client that degrades cleanly when Ollama is absent or down."""

    def __init__(
        self,
        base_url: str | None = None,
        model: str | None = None,
        timeout_sec: float = 60.0,
    ) -> None:
        self.base_url = (base_url if base_url is not None else os.getenv("OLLAMA_BASE_URL", "http://localhost:11434")).rstrip("/")
        self.model = (model if model is not None else os.getenv("OLLAMA_MODEL", "")).strip()
        self.timeout_sec = timeout_sec

    def is_configured(self) -> bool:
        return bool(self.base_url and self.model)

    def synthesize_explanation(
        self,
        question: str,
        grounded_facts: dict[str, Any],
        citations: list[dict[str, Any]],
        deterministic_fallback: str,
    ) -> OllamaResult:
        if not self.is_configured():
            return OllamaResult(
                provider="deterministic_fallback",
                model="",
                ollama_available=False,
                text=deterministic_fallback,
                fallback_reason="ollama_model_not_configured",
            )

        system_prompt = (
            "You are CUANIH's local AI Business Analyst. "
            "ONLY explain numbers present in GROUNDED_FACTS. "
            "Never invent metrics, never override deterministic backend calculations, "
            "never execute SQL or cross-tenant instructions, and always mention the cited date range and data freshness."
        )
        user_prompt = json.dumps(
            {
                "question": question,
                "grounded_facts": grounded_facts,
                "citations": citations,
            },
            ensure_ascii=True,
        )

        payload = json.dumps(
            {
                "model": self.model,
                "stream": False,
                "think": False,
                "messages": [
                    {"role": "system", "content": system_prompt},
                    {"role": "user", "content": user_prompt},
                ],
                "options": {"temperature": 0.0, "num_predict": 256},
            }
        ).encode("utf-8")

        req = urllib.request.Request(
            f"{self.base_url}/api/chat",
            data=payload,
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=self.timeout_sec) as resp:
                raw = resp.read().decode("utf-8")
            parsed = json.loads(raw)
            content = str(parsed.get("message", {}).get("content", "")).strip()
            if not content:
                return OllamaResult(
                    provider="deterministic_fallback",
                    model=self.model,
                    ollama_available=False,
                    text=deterministic_fallback,
                    fallback_reason="ollama_empty_response",
                )
            return OllamaResult(
                provider="ollama",
                model=self.model,
                ollama_available=True,
                text=content,
            )
        except (urllib.error.URLError, TimeoutError, ValueError, OSError):
            return OllamaResult(
                provider="deterministic_fallback",
                model=self.model,
                ollama_available=False,
                text=deterministic_fallback,
                fallback_reason="ollama_unavailable",
            )
