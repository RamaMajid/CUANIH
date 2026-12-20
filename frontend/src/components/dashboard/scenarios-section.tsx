"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";

import {
  createScenario,
  decideScenario,
  listScenarios,
  ScenarioRecord,
  TenantContextResponse,
} from "@/lib/api-client";

interface ScenariosSectionProps {
  tenant: TenantContextResponse;
}

export function ScenariosSection({ tenant }: ScenariosSectionProps) {
  const canCreate = tenant.permissions.includes("analytics:read");
  const canApprove = tenant.permissions.includes("tenant:manage");

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const [scenarios, setScenarios] = useState<ScenarioRecord[]>([]);

  const [name, setName] = useState("");
  const [scenarioType, setScenarioType] = useState<
    "pricing_margin" | "cashflow_stress" | "restock_optimization" | "custom"
  >("pricing_margin");
  const [objective, setObjective] = useState("maximize_net_profit");
  const [resultStatus, setResultStatus] = useState<"feasible" | "infeasible">("feasible");
  const [assumptionText, setAssumptionText] = useState("Price +5%, expected volume -2%");
  const [constraintText, setConstraintText] = useState("Minimum gross margin >= 35%");
  const [infeasibilityReason, setInfeasibilityReason] = useState("");
  const [saving, setSaving] = useState(false);

  const loadScenarios = useCallback(async () => {
    setLoading(true);
    setError(null);
    const res = await listScenarios(tenant.tenant_id);
    if (!res.ok) {
      setError(`${res.error.code}: ${res.error.message}`);
      setLoading(false);
      return;
    }
    setScenarios(res.data.items);
    setLoading(false);
  }, [tenant.tenant_id]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadScenarios();
    });
    return () => {
      cancelled = true;
    };
  }, [loadScenarios]);

  async function handleCreate(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!name.trim() || !objective.trim()) {
      setFeedback({ kind: "error", text: "Scenario name and objective are required." });
      return;
    }
    if (resultStatus === "infeasible" && !infeasibilityReason.trim()) {
      setFeedback({ kind: "error", text: "Provide an explicit infeasibility reason for infeasible scenarios." });
      return;
    }
    setSaving(true);
    const res = await createScenario(tenant.tenant_id, {
      name: name.trim(),
      scenario_type: scenarioType,
      objective: objective.trim(),
      assumptions: { note: assumptionText.trim() },
      constraints: { note: constraintText.trim() },
      result_status: resultStatus,
      summary: { label: "ESTIMATE", disclosure: "What-if projection subject to human review" },
      infeasibility_reasons: resultStatus === "infeasible" ? [infeasibilityReason.trim()] : [],
    });
    setSaving(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setName("");
    setInfeasibilityReason("");
    setFeedback({ kind: "success", text: `Saved scenario "${res.data.name}" pending human approval.` });
    await loadScenarios();
  }

  async function handleDecision(scenarioId: string, decision: "approved" | "rejected") {
    setFeedback(null);
    const res = await decideScenario(tenant.tenant_id, scenarioId, {
      decision,
      note: decision === "approved" ? "Approved by tenant owner in dashboard" : "Rejected in dashboard review",
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Scenario marked ${res.data.approval_status.toUpperCase()}.` });
    await loadScenarios();
  }

  return (
    <section aria-labelledby="scenarios-heading" className="main-grid">
      <div className="provenance-strip cascade-reveal reveal-0" role="note">
        <strong>What-If Planning &amp; Owner Approval:</strong>
        <span className="status-pill status-info">PLANNING ESTIMATE</span>
        <span>
          Test pricing, cash-flow, or restock plans safely before spending money. Nothing runs automatically without
          explicit business owner approval.
        </span>
      </div>

      {feedback ? (
        <p className={feedback.kind === "error" ? "alert alert-danger" : "alert alert-success"} role="status">
          {feedback.text}
        </p>
      ) : null}

      {error ? (
        <p className="alert alert-danger" role="alert">
          {error}
        </p>
      ) : null}

      <div className="split-layout">
        <article className="card cascade-reveal reveal-1">
          <div className="card-header">
            <div>
              <h2 id="scenarios-heading">Decision Scenarios ({scenarios.length})</h2>
              <p className="muted">
                Compare business plans side by side and record whether the owner approves or rejects each option.
              </p>
            </div>
            <span className={canApprove ? "status-pill status-active" : "status-pill status-idle"}>
              {canApprove ? "OWNER APPROVAL ENABLED" : "REVIEW ONLY"}
            </span>
          </div>

          <details className="formula-disclosure">
            <summary>How feasibility &amp; owner approval work</summary>
            <div className="formula-body">
              <span>
                A plan is marked Feasible when it stays within your stated budget, margin, or stock limits, and
                Infeasible when a limit would be broken. Infeasible plans cannot be approved until adjusted.
              </span>
            </div>
          </details>

          {loading ? (
            <div className="empty-state" role="status">
              Loading evaluated scenarios...
            </div>
          ) : scenarios.length === 0 ? (
            <div className="empty-state">
              No decision scenarios saved yet. Create a pricing, cash-flow, or restock scenario on the right.
            </div>
          ) : (
            <div className="status-column">
              {scenarios.map((sc) => {
                const feasible = sc.latest_result?.status === "feasible";
                return (
                  <div key={sc.id} className="def-card">
                    <div className="card-header">
                      <div>
                        <h3>{sc.name}</h3>
                        <p className="muted mono">
                          {sc.scenario_type} | objective: {sc.objective}
                        </p>
                      </div>
                      <div className="action-row">
                        <span className={feasible ? "status-pill status-active" : "status-pill status-danger"}>
                          {feasible ? "FEASIBLE" : "INFEASIBLE"}
                        </span>
                        <span
                          className={
                            sc.approval_status === "approved"
                              ? "status-pill status-active"
                              : sc.approval_status === "rejected"
                                ? "status-pill status-danger"
                                : "status-pill status-warning"
                          }
                        >
                          {sc.approval_status.replace("_", " ").toUpperCase()}
                        </span>
                      </div>
                    </div>

                    {sc.latest_result?.infeasibility_reasons && sc.latest_result.infeasibility_reasons.length > 0 ? (
                      <p className="alert alert-danger">
                        Infeasibility reason: {sc.latest_result.infeasibility_reasons.join("; ")}
                      </p>
                    ) : null}

                    <div className="action-row">
                      <span className="status-pill status-idle">Autonomous Execution Blocked</span>
                      {canApprove && sc.approval_status === "pending_approval" ? (
                        <>
                          <button
                            type="button"
                            className="btn-primary"
                            disabled={!feasible}
                            onClick={() => void handleDecision(sc.id, "approved")}
                          >
                            {feasible ? "Approve Scenario" : "Cannot Approve Infeasible"}
                          </button>
                          <button
                            type="button"
                            className="btn-danger"
                            onClick={() => void handleDecision(sc.id, "rejected")}
                          >
                            Reject
                          </button>
                        </>
                      ) : null}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </article>

        <article className="card card-dense cascade-reveal reveal-2">
          <div className="card-header">
            <h3>Create What-If Scenario</h3>
            <span className="status-pill status-info">ESTIMATE</span>
          </div>

          {!canCreate ? (
            <div className="empty-state">Creating scenarios requires the analytics:read permission.</div>
          ) : (
            <form className="form-stack" onSubmit={handleCreate} noValidate>
              <div className="field">
                <label htmlFor="sc-name">Scenario Name</label>
                <input
                  id="sc-name"
                  type="text"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="Ramadan Restock Plan"
                  required
                />
              </div>
              <div className="form-row">
                <div className="field">
                  <label htmlFor="sc-type">Category</label>
                  <select
                    id="sc-type"
                    value={scenarioType}
                    onChange={(e) =>
                      setScenarioType(
                        e.target.value as "pricing_margin" | "cashflow_stress" | "restock_optimization" | "custom",
                      )
                    }
                  >
                    <option value="pricing_margin">Pricing &amp; Margin</option>
                    <option value="cashflow_stress">Cash-Flow Stress</option>
                    <option value="restock_optimization">Restock Optimization</option>
                    <option value="custom">Custom</option>
                  </select>
                </div>
                <div className="field">
                  <label htmlFor="sc-status">Evaluation Status</label>
                  <select
                    id="sc-status"
                    value={resultStatus}
                    onChange={(e) => setResultStatus(e.target.value as "feasible" | "infeasible")}
                  >
                    <option value="feasible">Feasible</option>
                    <option value="infeasible">Infeasible (Constraint Violated)</option>
                  </select>
                </div>
              </div>
              <div className="field">
                <label htmlFor="sc-objective">Objective</label>
                <input
                  id="sc-objective"
                  type="text"
                  value={objective}
                  onChange={(e) => setObjective(e.target.value)}
                />
              </div>
              <div className="field">
                <label htmlFor="sc-assumptions">Assumptions Disclosure</label>
                <input
                  id="sc-assumptions"
                  type="text"
                  value={assumptionText}
                  onChange={(e) => setAssumptionText(e.target.value)}
                />
              </div>
              <div className="field">
                <label htmlFor="sc-constraints">Explicit Constraints</label>
                <input
                  id="sc-constraints"
                  type="text"
                  value={constraintText}
                  onChange={(e) => setConstraintText(e.target.value)}
                />
              </div>
              {resultStatus === "infeasible" ? (
                <div className="field">
                  <label htmlFor="sc-infeasible">Infeasibility Reason</label>
                  <input
                    id="sc-infeasible"
                    type="text"
                    value={infeasibilityReason}
                    onChange={(e) => setInfeasibilityReason(e.target.value)}
                    placeholder="Minimum order cost exceeds available cash budget"
                    required
                  />
                </div>
              ) : null}
              <button type="submit" className="btn-primary" disabled={saving}>
                {saving ? "Saving Scenario..." : "Save Scenario for Review"}
              </button>
            </form>
          )}
        </article>
      </div>
    </section>
  );
}
