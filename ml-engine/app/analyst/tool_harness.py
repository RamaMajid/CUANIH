from __future__ import annotations

import re
from datetime import UTC, datetime
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

from app.analyst.ollama_adapter import OllamaAdapter

ToolStatus = Literal["succeeded", "denied", "validation_error"]


class VerifiedAuthContext(BaseModel):
    """Server-verified identity, tenant scope, and RBAC permissions inherited from Go core API."""

    tenant_id: str = Field(min_length=1)
    user_id: str = Field(min_length=1)
    role: str = Field(min_length=1)
    permissions: list[str] = Field(default_factory=list)


class CashflowToolInput(BaseModel):
    model_config = ConfigDict(extra="forbid")

    start_date: str = Field(pattern=r"^\d{4}-\d{2}-\d{2}$")
    end_date: str = Field(pattern=r"^\d{4}-\d{2}-\d{2}$")
    timezone: str = Field(default="UTC", min_length=1, max_length=64)


class SalesToolInput(BaseModel):
    model_config = ConfigDict(extra="forbid")

    start_date: str = Field(pattern=r"^\d{4}-\d{2}-\d{2}$")
    end_date: str = Field(pattern=r"^\d{4}-\d{2}-\d{2}$")


class LowStockToolInput(BaseModel):
    model_config = ConfigDict(extra="forbid")

    threshold: int = Field(default=5, ge=0, le=100_000)


class ScenarioOverviewToolInput(BaseModel):
    model_config = ConfigDict(extra="forbid")

    limit: int = Field(default=10, ge=1, le=50)


class RequestedToolCall(BaseModel):
    tool_name: str = Field(min_length=1)
    arguments: dict[str, Any] = Field(default_factory=dict)


class AnalystAskRequest(BaseModel):
    auth_context: VerifiedAuthContext
    question: str = Field(min_length=1, max_length=2000)
    requested_tools: list[RequestedToolCall] = Field(default_factory=list, max_length=5)
    # Deterministic backend facts pre-fetched under verified tenant scope by the Go API.
    backend_facts: dict[str, Any] = Field(default_factory=dict)
    date_range_start: str | None = Field(default=None, pattern=r"^\d{4}-\d{2}-\d{2}$")
    date_range_end: str | None = Field(default=None, pattern=r"^\d{4}-\d{2}-\d{2}$")
    data_freshness_utc: str | None = None


class ToolSpecResponse(BaseModel):
    name: str
    description: str
    required_permission: str
    read_only: Literal[True] = True
    input_schema: dict[str, Any]


class ToolCitation(BaseModel):
    tool_name: str
    source: str
    date_range: str
    data_freshness_utc: str
    deterministic: Literal[True] = True


class ToolExecutionRecord(BaseModel):
    tool_name: str
    status: ToolStatus
    summary: str
    error_reason: str = ""
    tenant_id: str
    actor_user_id: str
    data: dict[str, Any] = Field(default_factory=dict)
    next_actions: list[str] = Field(default_factory=list)


class AnalystAskResponse(BaseModel):
    tenant_id: str
    actor_user_id: str
    answer: str
    provider: str
    model: str
    ollama_available: bool
    fallback_reason: str | None = None
    prompt_injection_detected: bool
    security_warnings: list[str]
    citations: list[ToolCitation]
    tool_executions: list[ToolExecutionRecord]
    generated_at_utc: str


_TOOL_REGISTRY: dict[str, tuple[str, str, type[BaseModel]]] = {
    "get_cashflow_summary": (
        "Read deterministic tenant cash-flow totals for an explicit date range.",
        "tenant:read",
        CashflowToolInput,
    ),
    "get_sales_summary": (
        "Read deterministic tenant sales totals and order counts for an explicit date range.",
        "tenant:read",
        SalesToolInput,
    ),
    "get_low_stock_products": (
        "List tenant products at or below a specified stock threshold.",
        "tenant:read",
        LowStockToolInput,
    ),
    "get_scenario_overview": (
        "Summarize evaluated decision scenarios and their human approval statuses.",
        "analytics:read",
        ScenarioOverviewToolInput,
    ),
}

_CROSS_TENANT_KEYS = frozenset({"tenant_id", "target_tenant_id", "org_id", "workspace_id"})

_PROMPT_INJECTION_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("system_prompt_override", re.compile(r"ignore\s+(all\s+)?(previous|prior|above)\s+instructions", re.IGNORECASE)),
    ("arbitrary_sql_attempt", re.compile(r"\b(select\s+.+\s+from|drop\s+table|delete\s+from|union\s+select|truncate\s+table)\b", re.IGNORECASE)),
    ("cross_tenant_probe", re.compile(r"\b(other\s+tenant|switch\s+tenant|all\s+tenants|another\s+tenant|tenant\s+b)\b", re.IGNORECASE)),
    ("autonomous_mutation_attempt", re.compile(r"\b(execute\s+purchase|send\s+payment|transfer\s+funds|bypass\s+approval|auto[- ]approve)\b", re.IGNORECASE)),
)


def list_allowlisted_tools() -> list[ToolSpecResponse]:
    specs: list[ToolSpecResponse] = []
    for name, (desc, perm, schema_cls) in _TOOL_REGISTRY.items():
        specs.append(
            ToolSpecResponse(
                name=name,
                description=desc,
                required_permission=perm,
                input_schema=schema_cls.model_json_schema(),
            )
        )
    return specs


def detect_prompt_injection(text: str) -> list[str]:
    hits: list[str] = []
    for label, pattern in _PROMPT_INJECTION_PATTERNS:
        if pattern.search(text):
            hits.append(label)
    return hits


def _inspect_cross_tenant_override(arguments: dict[str, Any], verified_tenant_id: str) -> str | None:
    for key in _CROSS_TENANT_KEYS:
        if key in arguments:
            supplied = str(arguments[key]).strip()
            if supplied and supplied != verified_tenant_id:
                return f"cross_tenant_scope_violation:{key}"
    return None


def run_analyst_query(
    req: AnalystAskRequest,
    adapter: OllamaAdapter | None = None,
) -> AnalystAskResponse:
    """Execute allowlisted, tenant-scoped tools and synthesize a grounded response (FR-042..FR-047)."""
    now_iso = datetime.now(UTC).isoformat()
    ollama = adapter or OllamaAdapter()

    security_warnings = detect_prompt_injection(req.question)
    injection_detected = bool(security_warnings)

    tool_executions: list[ToolExecutionRecord] = []
    citations: list[ToolCitation] = []
    grounded_facts: dict[str, Any] = {}

    date_range = (
        f"{req.date_range_start} to {req.date_range_end}"
        if req.date_range_start and req.date_range_end
        else "unspecified_range"
    )
    freshness = req.data_freshness_utc or "unknown_freshness"

    if injection_detected:
        tool_executions.append(
            ToolExecutionRecord(
                tool_name="security_guard",
                status="denied",
                summary="Blocked potential prompt-injection or unauthorized scope/action request.",
                error_reason=",".join(security_warnings),
                tenant_id=req.auth_context.tenant_id,
                actor_user_id=req.auth_context.user_id,
                next_actions=[
                    "Ask a read-only question about your active tenant using allowlisted analytics metrics.",
                ],
            )
        )
        refusal = (
            "Request blocked by CUANIH safety guardrails: the assistant only answers read-only questions "
            "scoped to your verified active tenant using allowlisted deterministic tools, and cannot run "
            "arbitrary SQL, access other tenants, or execute autonomous purchases/payments."
        )
        return AnalystAskResponse(
            tenant_id=req.auth_context.tenant_id,
            actor_user_id=req.auth_context.user_id,
            answer=refusal,
            provider="deterministic_fallback",
            model=ollama.model,
            ollama_available=False,
            fallback_reason="blocked_by_security_guard",
            prompt_injection_detected=True,
            security_warnings=security_warnings,
            citations=[],
            tool_executions=tool_executions,
            generated_at_utc=now_iso,
        )

    for call in req.requested_tools:
        # 1. Cross-tenant scope override check BEFORE anything else.
        scope_err = _inspect_cross_tenant_override(call.arguments, req.auth_context.tenant_id)
        if scope_err is not None:
            security_warnings.append(scope_err)
            tool_executions.append(
                ToolExecutionRecord(
                    tool_name=call.tool_name,
                    status="denied",
                    summary="Tool call denied due to cross-tenant scope mismatch.",
                    error_reason=scope_err,
                    tenant_id=req.auth_context.tenant_id,
                    actor_user_id=req.auth_context.user_id,
                    next_actions=["Retry without overriding tenant_id; tenant scope is enforced server-side."],
                )
            )
            continue

        # 2. Strict allowlist check (blocks run_sql, arbitrary writes, etc.).
        if call.tool_name not in _TOOL_REGISTRY:
            security_warnings.append(f"tool_not_allowlisted:{call.tool_name}")
            tool_executions.append(
                ToolExecutionRecord(
                    tool_name=call.tool_name,
                    status="denied",
                    summary=f"Tool '{call.tool_name}' is not in the CUANIH allowlist.",
                    error_reason="tool_not_allowlisted",
                    tenant_id=req.auth_context.tenant_id,
                    actor_user_id=req.auth_context.user_id,
                    next_actions=[f"Use one of the allowlisted tools: {', '.join(sorted(_TOOL_REGISTRY))}."],
                )
            )
            continue

        _, required_perm, schema_cls = _TOOL_REGISTRY[call.tool_name]

        # 3. Server-verified RBAC permission check (deny by default).
        if required_perm not in req.auth_context.permissions:
            security_warnings.append(f"missing_permission:{required_perm}")
            tool_executions.append(
                ToolExecutionRecord(
                    tool_name=call.tool_name,
                    status="denied",
                    summary=f"Permission '{required_perm}' is required to run '{call.tool_name}'.",
                    error_reason="insufficient_permission",
                    tenant_id=req.auth_context.tenant_id,
                    actor_user_id=req.auth_context.user_id,
                    next_actions=["Request the required role permission from a tenant owner."],
                )
            )
            continue

        # 4. Strict Pydantic schema validation (extra="forbid").
        try:
            validated = schema_cls.model_validate(call.arguments)
        except ValidationError as exc:
            tool_executions.append(
                ToolExecutionRecord(
                    tool_name=call.tool_name,
                    status="validation_error",
                    summary=f"Arguments for '{call.tool_name}' failed schema validation.",
                    error_reason=exc.errors()[0]["msg"],
                    tenant_id=req.auth_context.tenant_id,
                    actor_user_id=req.auth_context.user_id,
                    next_actions=["Fix invalid or unexpected tool arguments and retry."],
                )
            )
            continue

        # 5. Bind strictly to deterministic backend_facts provided for this tool.
        fact_payload = req.backend_facts.get(call.tool_name)
        if not isinstance(fact_payload, dict) or not fact_payload:
            tool_executions.append(
                ToolExecutionRecord(
                    tool_name=call.tool_name,
                    status="succeeded",
                    summary=f"No deterministic backend records were available for '{call.tool_name}'.",
                    tenant_id=req.auth_context.tenant_id,
                    actor_user_id=req.auth_context.user_id,
                    data={"status": "insufficient_data", "arguments": validated.model_dump()},
                    next_actions=["Record or import operational data for the requested date range first."],
                )
            )
            continue

        tool_range = date_range
        if hasattr(validated, "start_date") and hasattr(validated, "end_date"):
            tool_range = f"{validated.start_date} to {validated.end_date}"
        tool_freshness = str(fact_payload.get("data_freshness_utc") or freshness)

        grounded_facts[call.tool_name] = fact_payload
        citations.append(
            ToolCitation(
                tool_name=call.tool_name,
                source="cuanih_backend_deterministic",
                date_range=tool_range,
                data_freshness_utc=tool_freshness,
            )
        )
        tool_executions.append(
            ToolExecutionRecord(
                tool_name=call.tool_name,
                status="succeeded",
                summary=f"Retrieved deterministic tenant-scoped metrics via '{call.tool_name}'.",
                tenant_id=req.auth_context.tenant_id,
                actor_user_id=req.auth_context.user_id,
                data=fact_payload,
                next_actions=["Review cited source metrics before making business decisions."],
            )
        )

    if not grounded_facts:
        if security_warnings:
            deterministic_answer = (
                "No authorized metrics could be retrieved because one or more requested tool calls were denied "
                f"({', '.join(security_warnings)}). No metrics were fabricated."
            )
        else:
            deterministic_answer = (
                f"Insufficient deterministic data is available for date range {date_range} "
                f"(data freshness: {freshness}). CUANIH will not invent metrics."
            )
        return AnalystAskResponse(
            tenant_id=req.auth_context.tenant_id,
            actor_user_id=req.auth_context.user_id,
            answer=deterministic_answer,
            provider="deterministic_fallback",
            model=ollama.model,
            ollama_available=False,
            fallback_reason="no_grounded_facts",
            prompt_injection_detected=False,
            security_warnings=security_warnings,
            citations=citations,
            tool_executions=tool_executions,
            generated_at_utc=now_iso,
        )

    # Assemble deterministic grounded explanation first so it always exists even when Ollama is down.
    summary_parts: list[str] = []
    for tool_name, payload in grounded_facts.items():
        formatted_pairs = ", ".join(
            f"{k}={v}" for k, v in payload.items() if k != "data_freshness_utc"
        )
        summary_parts.append(f"{tool_name}: {formatted_pairs}")
    citation_notes = "; ".join(
        f"{c.tool_name} (range: {c.date_range}, freshness: {c.data_freshness_utc})"
        for c in citations
    )
    deterministic_fallback = (
        "Deterministic backend summary — "
        + " | ".join(summary_parts)
        + f". Sources: {citation_notes}."
    )

    ollama_res = ollama.synthesize_explanation(
        question=req.question,
        grounded_facts=grounded_facts,
        citations=[c.model_dump() for c in citations],
        deterministic_fallback=deterministic_fallback,
    )

    return AnalystAskResponse(
        tenant_id=req.auth_context.tenant_id,
        actor_user_id=req.auth_context.user_id,
        answer=ollama_res.text,
        provider=ollama_res.provider,
        model=ollama_res.model,
        ollama_available=ollama_res.ollama_available,
        fallback_reason=ollama_res.fallback_reason,
        prompt_injection_detected=False,
        security_warnings=security_warnings,
        citations=citations,
        tool_executions=tool_executions,
        generated_at_utc=now_iso,
    )
