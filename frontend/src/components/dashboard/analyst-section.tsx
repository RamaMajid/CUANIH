"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";

import {
  AnalystAskResponse,
  AnalystToolSpec,
  askAnalyst,
  listAnalystTools,
  TenantContextResponse,
} from "@/lib/api-client";

interface AnalystSectionProps {
  tenant: TenantContextResponse;
  startDate: string;
  endDate: string;
}

const QUICK_PROMPTS: Array<{ label: string; toolName: string; prompt: string }> = [
  {
    label: "Cash-flow period summary",
    toolName: "get_cashflow_summary",
    prompt: "Summarize total income, expenses, and net cash flow for the active date window.",
  },
  {
    label: "Top products & catalog overview",
    toolName: "get_products_overview",
    prompt: "List our active catalog items and highlight our core product pricing.",
  },
  {
    label: "Pending decision scenarios",
    toolName: "get_scenarios_overview",
    prompt: "Summarize which scenarios are pending owner approval and their feasibility status.",
  },
];

export function AnalystSection({ tenant, startDate, endDate }: AnalystSectionProps) {
  const [tools, setTools] = useState<AnalystToolSpec[]>([]);
  const [loadingTools, setLoadingTools] = useState(true);
  const [selectedTool, setSelectedTool] = useState("get_cashflow_summary");
  const [question, setQuestion] = useState("");
  const [conversationId, setConversationId] = useState<string | undefined>(undefined);
  const [asking, setAsking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [turns, setTurns] = useState<AnalystAskResponse[]>([]);

  const loadTools = useCallback(async () => {
    setLoadingTools(true);
    const res = await listAnalystTools(tenant.tenant_id);
    if (res.ok) {
      setTools(res.data.tools);
      if (res.data.tools.length > 0) {
        setSelectedTool(res.data.tools[0].name);
      }
    }
    setLoadingTools(false);
  }, [tenant.tenant_id]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (cancelled) return;
      setTurns([]);
      setConversationId(undefined);
      void loadTools();
    });
    return () => {
      cancelled = true;
    };
  }, [loadTools]);

  function applyQuickPrompt(toolName: string, prompt: string) {
    const matched = tools.find((t) => t.name === toolName);
    if (matched) {
      setSelectedTool(matched.name);
    }
    setQuestion(prompt);
    document.getElementById("ai-question")?.focus();
  }

  async function handleAsk(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    if (!question.trim()) {
      setError("Enter a business question before sending.");
      return;
    }

    const toolSpec = tools.find((t) => t.name === selectedTool);
    const toolArgs: Record<string, unknown> = {};
    if (toolSpec?.allowed_params.includes("start_date")) {
      toolArgs.start_date = startDate;
    }
    if (toolSpec?.allowed_params.includes("end_date")) {
      toolArgs.end_date = endDate;
    }

    setAsking(true);
    const res = await askAnalyst(tenant.tenant_id, {
      conversation_id: conversationId,
      question: question.trim(),
      requested_tools: selectedTool ? [{ tool_name: selectedTool, arguments: toolArgs }] : [],
    });
    setAsking(false);

    if (!res.ok) {
      setError(`${res.error.code}: ${res.error.message}`);
      return;
    }

    setConversationId(res.data.conversation_id);
    setTurns((prev) => [...prev, res.data]);
    setQuestion("");
  }

  return (
    <section aria-labelledby="analyst-heading" className="main-grid">
      <div className="analyst-bento">
        <aside className="status-column cascade-reveal reveal-0" aria-label="Analyst controls and tools">
          <article className="card">
            <div className="card-header">
              <h3>Quick Prompts</h3>
              <span className="status-pill status-info">GUIDED</span>
            </div>
            <div className="quick-actions-grid">
              {QUICK_PROMPTS.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  className="quick-prompt-btn"
                  onClick={() => applyQuickPrompt(item.toolName, item.prompt)}
                >
                  {item.label}
                </button>
              ))}
            </div>
          </article>

          <article className="card">
            <div className="card-header">
              <h3>Data Safety &amp; Approved Tools</h3>
              <span className="status-pill status-active">READ-ONLY</span>
            </div>
            <p className="muted">
              Your AI Analyst can only read verified records for <span className="mono">{tenant.tenant_name}</span>.
              It cannot edit balances, place orders, or access any other business.
            </p>
            <details className="formula-disclosure">
              <summary>View approved read-only tools ({tools.length})</summary>
              <div className="formula-body">
                {loadingTools ? (
                  <span>Loading tool list...</span>
                ) : (
                  <dl className="kv-list">
                    {tools.map((t) => (
                      <div key={t.name}>
                        <dt className="mono">{t.name}</dt>
                        <dd>
                          {t.description} <span className="kpi-meta mono">({t.required_permission})</span>
                        </dd>
                      </div>
                    ))}
                  </dl>
                )}
              </div>
            </details>
          </article>
        </aside>

        <article className="card card-dense cascade-reveal reveal-1">
          <div className="card-header">
            <div>
              <h2 id="analyst-heading">Local AI Business Analyst</h2>
              <p className="muted">
                Ask plain-language questions about your cash flow, catalog, or plans for{" "}
                <span className="mono">{tenant.tenant_name}</span>. Every answer cites the exact data window used and
                still works offline if Ollama is unavailable.
              </p>
            </div>
            <span className="status-pill status-info">VERIFIED DATA</span>
          </div>

          {error ? (
            <p className="alert alert-danger" role="alert">
              {error}
            </p>
          ) : null}

          <form className="form-stack" onSubmit={handleAsk} noValidate>
            <div className="form-row">
              <div className="field">
                <label htmlFor="ai-tool">Allowlisted Read-Only Tool</label>
                <select
                  id="ai-tool"
                  value={selectedTool}
                  onChange={(e) => setSelectedTool(e.target.value)}
                  disabled={loadingTools}
                >
                  {tools.map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.name} (requires {t.required_permission})
                    </option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label htmlFor="ai-range">Active Date Window</label>
                <input
                  id="ai-range"
                  type="text"
                  className="mono"
                  value={`${startDate} to ${endDate}`}
                  readOnly
                />
              </div>
            </div>

            <div className="field">
              <label htmlFor="ai-question">Ask about your verified business data</label>
              <input
                id="ai-question"
                type="text"
                value={question}
                onChange={(e) => setQuestion(e.target.value)}
                placeholder="Summarize net cash flow and transaction count for this period"
                required
              />
            </div>

            <div className="action-row">
              <button type="submit" className="btn-primary" disabled={asking || loadingTools}>
                {asking ? "Querying Verified Tools..." : "Ask Local Analyst"}
              </button>
              {turns.length > 0 ? (
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => {
                    setTurns([]);
                    setConversationId(undefined);
                  }}
                >
                  New Conversation
                </button>
              ) : null}
            </div>
          </form>

          {turns.length === 0 ? (
            <div className="empty-state">
              Choose a quick prompt on the left or type a question above. Responses always cite the tool, date range,
              and freshness timestamp used.
            </div>
          ) : (
            <div className="chat-feed" aria-live="polite">
              {turns.map((turn) => (
                <div key={turn.assistant_message.id} className="chat-feed">
                  <div className="chat-bubble">
                    <div className="kpi-label">
                      <span>You</span>
                      <span className="mono">{turn.user_message.created_at.slice(11, 19)} UTC</span>
                    </div>
                    <p className="chat-text">{turn.user_message.content}</p>
                  </div>

                  <div className="chat-bubble assistant">
                    <div className="card-header">
                      <strong>CUANIH Analyst</strong>
                      <div className="action-row">
                        <span
                          className={
                            turn.ollama_available ? "status-pill status-active" : "status-pill status-info"
                          }
                        >
                          {turn.ollama_available
                            ? `OLLAMA: ${turn.assistant_message.model_name}`
                            : "DETERMINISTIC FALLBACK"}
                        </span>
                        {turn.prompt_injection_detected ? (
                          <span className="status-pill status-danger">SAFETY GUARD BLOCKED</span>
                        ) : null}
                      </div>
                    </div>

                    <p className="chat-text">{turn.assistant_message.content}</p>

                    <details className="formula-disclosure">
                      <summary>Sources, tools &amp; freshness</summary>
                      <div className="formula-body">
                        {turn.citations.length > 0 ? (
                          <dl className="kv-list">
                            {turn.citations.map((c, idx) => (
                              <div key={`${c.tool_name}-${idx}`}>
                                <dt className="mono">
                                  {c.tool_name} ({c.source})
                                </dt>
                                <dd className="mono">
                                  Range: {c.date_range} | Freshness: {c.data_freshness_utc}
                                </dd>
                              </div>
                            ))}
                          </dl>
                        ) : (
                          <span>No external citations returned for this turn.</span>
                        )}

                        {turn.tool_executions.length > 0 ? (
                          <div className="action-row">
                            {turn.tool_executions.map((ex) => (
                              <span
                                key={ex.id}
                                className={
                                  ex.status === "succeeded"
                                    ? "status-pill status-active"
                                    : "status-pill status-danger"
                                }
                              >
                                {ex.tool_name}: {ex.status.toUpperCase()}
                                {ex.error_reason ? ` (${ex.error_reason})` : ""}
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                    </details>
                  </div>
                </div>
              ))}
            </div>
          )}
        </article>
      </div>
    </section>
  );
}
