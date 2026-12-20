"use client";

import { useCallback, useEffect, useMemo, useState } from "react";

import {
  AnomalyDetectionResponse,
  CashFlowForecastResponse,
  DemandForecastResponse,
  DriftEvaluateResponse,
  evaluateAnomalyCandidates,
  evaluateCashFlowForecast,
  evaluateDemandForecast,
  evaluateDrift,
  evaluateStockoutRisk,
  FinanceTransaction,
  listFinanceTransactions,
  listModelVersions,
  listProducts,
  listSales,
  ModelVersionRecord,
  Product,
  rollbackModelVersion,
  Sale,
  StockoutRiskResponse,
  TenantContextResponse,
} from "@/lib/api-client";

import { ChartDataPoint, TrendChart } from "./trend-chart";

interface MLInsightsSectionProps {
  tenant: TenantContextResponse;
}

function todayISO(): string {
  return new Date().toISOString().slice(0, 10);
}

export function MLInsightsSection({ tenant }: MLInsightsSectionProps) {
  const canReadAnalytics = tenant.permissions.includes("analytics:read");

  const [loadingSource, setLoadingSource] = useState(true);
  const [products, setProducts] = useState<Product[]>([]);
  const [sales, setSales] = useState<Sale[]>([]);
  const [transactions, setTransactions] = useState<FinanceTransaction[]>([]);
  const [selectedProductId, setSelectedProductId] = useState("");
  const [onHandInput, setOnHandInput] = useState("20");
  const [inventoryCapEnabled, setInventoryCapEnabled] = useState(false);

  const [running, setRunning] = useState(false);
  const [bridgeError, setBridgeError] = useState<string | null>(null);
  const [demandRes, setDemandRes] = useState<DemandForecastResponse | null>(null);
  const [stockRes, setStockRes] = useState<StockoutRiskResponse | null>(null);
  const [cashflowRes, setCashflowRes] = useState<CashFlowForecastResponse | null>(null);
  const [anomalyRes, setAnomalyRes] = useState<AnomalyDetectionResponse | null>(null);
  const [driftRes, setDriftRes] = useState<DriftEvaluateResponse | null>(null);
  const [modelVersions, setModelVersions] = useState<ModelVersionRecord[]>([]);
  const [rollbackMsg, setRollbackMsg] = useState<string | null>(null);
  const canManageModels = tenant.permissions.includes("tenant:manage");

  const loadOperationalData = useCallback(async () => {
    setLoadingSource(true);
    const [pRes, sRes, tRes] = await Promise.all([
      listProducts(tenant.tenant_id),
      listSales(tenant.tenant_id),
      listFinanceTransactions(tenant.tenant_id),
    ]);
    const prodItems = pRes.ok ? pRes.data.items : [];
    setProducts(prodItems);
    setSales(sRes.ok ? sRes.data.items : []);
    setTransactions(tRes.ok ? tRes.data.items : []);
    if (prodItems.length > 0 && !selectedProductId) {
      setSelectedProductId(prodItems[0].id);
    }
    setLoadingSource(false);
  }, [tenant.tenant_id, selectedProductId]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadOperationalData();
    });
    return () => {
      cancelled = true;
    };
  }, [loadOperationalData]);

  const dailyDemandHistory = useMemo(() => {
    const byDate = new Map<string, number>();
    for (const s of sales) {
      const dateStr = s.occurred_at.slice(0, 10);
      const items = s.items ?? [];
      for (const item of items) {
        if (!selectedProductId || item.product_id === selectedProductId) {
          const qty = Number(item.quantity);
          if (Number.isFinite(qty) && qty >= 0) {
            byDate.set(dateStr, (byDate.get(dateStr) ?? 0) + qty);
          }
        }
      }
    }
    return Array.from(byDate.entries())
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([date, quantity]) => ({ date, quantity }));
  }, [sales, selectedProductId]);

  const dailyCashflowHistory = useMemo(() => {
    const byDate = new Map<string, { income: number; expense: number }>();
    for (const tx of transactions) {
      const dateStr = tx.occurred_at.slice(0, 10);
      const amt = Number(tx.amount);
      if (!Number.isFinite(amt) || amt < 0) continue;
      const cur = byDate.get(dateStr) ?? { income: 0, expense: 0 };
      if (tx.direction === "income") {
        cur.income += amt;
      } else {
        cur.expense += amt;
      }
      byDate.set(dateStr, cur);
    }
    return Array.from(byDate.entries())
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([date, v]) => ({ date, income: v.income, expense: v.expense }));
  }, [transactions]);

  async function handleRunIntelligenceSuite() {
    setBridgeError(null);
    setRunning(true);
    const refDate = todayISO();
    const targetProd = selectedProductId || "all-products";
    const onHand = Number(onHandInput);

    const txObs = transactions
      .map((tx) => ({
        transaction_id: tx.id,
        occurred_date: tx.occurred_at.slice(0, 10),
        account_id: tx.account_id,
        category_name: tx.category_id,
        direction: tx.direction,
        amount: Number(tx.amount),
      }))
      .filter((t) => Number.isFinite(t.amount) && t.amount > 0);

    const sortedAmounts = transactions
      .slice()
      .sort((a, b) => a.occurred_at.localeCompare(b.occurred_at))
      .map((t) => Number(t.amount))
      .filter((v) => Number.isFinite(v) && v >= 0);
    const mid = Math.max(1, Math.floor(sortedAmounts.length / 2));
    const refVals = sortedAmounts.slice(0, mid);
    const curVals = sortedAmounts.slice(mid);

    const [dRes, stRes, cfRes, anRes, drRes, mvRes] = await Promise.all([
      evaluateDemandForecast(tenant.tenant_id, {
        product_id: targetProd,
        reference_date: refDate,
        horizon_days: 7,
        data_origin: "production",
        history: dailyDemandHistory,
      }),
      evaluateStockoutRisk(tenant.tenant_id, {
        product_id: targetProd,
        reference_date: refDate,
        inventory_capability_enabled: inventoryCapEnabled,
        on_hand_quantity: Number.isFinite(onHand) && onHand >= 0 ? onHand : 0,
        lead_time_days: 7,
        data_origin: "production",
        history: dailyDemandHistory,
      }),
      evaluateCashFlowForecast(tenant.tenant_id, {
        currency_code: tenant.currency,
        reference_date: refDate,
        horizon_days: 14,
        data_origin: "production",
        history: dailyCashflowHistory,
      }),
      evaluateAnomalyCandidates(tenant.tenant_id, {
        currency_code: tenant.currency,
        reference_date: refDate,
        data_origin: "production",
        transactions: txObs,
      }),
      evaluateDrift(tenant.tenant_id, {
        model_version_id: "active-production-check",
        feature_or_target_name: "transaction_amount",
        reference_values: refVals.length > 0 ? refVals : [0],
        current_values: curVals.length > 0 ? curVals : [0],
        min_samples: 10,
      }),
      listModelVersions(tenant.tenant_id),
    ]);

    setRunning(false);

    if (!dRes.ok) {
      setBridgeError(`${dRes.error.code}: ${dRes.error.message}`);
      return;
    }

    setDemandRes(dRes.data);
    setStockRes(stRes.ok ? stRes.data : null);
    setCashflowRes(cfRes.ok ? cfRes.data : null);
    setAnomalyRes(anRes.ok ? anRes.data : null);
    setDriftRes(drRes.ok ? drRes.data : null);
    setModelVersions(mvRes.ok ? mvRes.data : []);
  }

  const demandChartPoints: ChartDataPoint[] = useMemo(() => {
    const pts: ChartDataPoint[] = dailyDemandHistory.slice(-14).map((d) => ({
      label: d.date.slice(5),
      value: d.quantity,
      kind: "actual",
    }));
    if (demandRes?.status === "ok") {
      for (const f of demandRes.forecast) {
        pts.push({
          label: f.date.slice(5),
          value: f.predicted_quantity,
          kind: "forecast",
          lower: f.lower_bound,
          upper: f.upper_bound,
        });
      }
    }
    return pts;
  }, [dailyDemandHistory, demandRes]);

  const cashflowChartPoints: ChartDataPoint[] = useMemo(() => {
    const pts: ChartDataPoint[] = dailyCashflowHistory.slice(-14).map((d) => ({
      label: d.date.slice(5),
      value: d.income - d.expense,
      kind: "actual",
    }));
    if (cashflowRes?.status === "ok") {
      for (const f of cashflowRes.forecast) {
        pts.push({
          label: f.date.slice(5),
          value: f.predicted_net,
          kind: "forecast",
          lower: f.net_lower_bound,
          upper: f.net_upper_bound,
        });
      }
    }
    return pts;
  }, [dailyCashflowHistory, cashflowRes]);

  async function handleRollback(versionId: string) {
    setRollbackMsg(null);
    const res = await rollbackModelVersion(
      tenant.tenant_id,
      versionId,
      "Controlled owner rollback from ML Insights dashboard",
    );
    if (!res.ok) {
      setRollbackMsg(`Rollback failed: ${res.error.message}`);
      return;
    }
    setRollbackMsg(
      `Rolled back ${res.data.rolled_back_version.version} and restored ${res.data.restored_production_version.version} to production.`,
    );
    await loadOperationalData();
  }

  if (!canReadAnalytics) {
    return (
      <section aria-labelledby="ml-heading" className="card cascade-reveal reveal-0">
        <h2 id="ml-heading">ML Insights &amp; ModelOps</h2>
        <div className="empty-state">
          Your current role (<span className="mono">{tenant.role}</span>) does not include{" "}
          <span className="mono">analytics:read</span>. Switch to an owner or analyst role to evaluate forecasts,
          anomaly candidates, and drift checks.
        </div>
      </section>
    );
  }

  return (
    <section aria-labelledby="ml-heading" className="main-grid">
      <div className="provenance-strip cascade-reveal reveal-0" role="note">
        <strong>How Forecasts Stay Honest:</strong>
        <span className="status-pill status-info">CHECKED AGAINST SIMPLE BASELINE</span>
        <span className="status-pill status-warning">TELLS YOU WHEN HISTORY IS TOO SHORT</span>
        <span className="status-pill status-idle">HUMAN REVIEW REQUIRED</span>
      </div>

      <article className="card card-dense cascade-reveal reveal-1">
        <div className="card-header">
          <div>
            <h2 id="ml-heading">Forecasts, Unusual Activity &amp; Data Health</h2>
            <p className="muted">
              Estimate upcoming product demand and 14-day cash flow, spot unusual transactions to double-check, and
              see if recent sales patterns have shifted. Based on{" "}
              <span className="mono">{dailyDemandHistory.length}</span> sales days,{" "}
              <span className="mono">{dailyCashflowHistory.length}</span> cash-flow days, and{" "}
              <span className="mono">{transactions.length}</span> recorded transactions.
            </p>
          </div>
          <button
            type="button"
            className="btn-primary"
            disabled={running || loadingSource}
            onClick={() => void handleRunIntelligenceSuite()}
          >
            {running ? "Running Forecasts..." : "Run Forecasts & Checks"}
          </button>
        </div>

        <div className="form-row">
          <div className="field">
            <label htmlFor="ml-product">Product for Demand &amp; Stockout Risk</label>
            <select
              id="ml-product"
              value={selectedProductId}
              onChange={(e) => setSelectedProductId(e.target.value)}
            >
              <option value="">All Products Combined</option>
              {products.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label htmlFor="ml-onhand">On-Hand Stock (Units)</label>
            <input
              id="ml-onhand"
              type="text"
              inputMode="decimal"
              className="mono"
              value={onHandInput}
              onChange={(e) => setOnHandInput(e.target.value)}
            />
          </div>
          <div className="field">
            <label htmlFor="ml-inv-cap">Inventory Capability Gate</label>
            <select
              id="ml-inv-cap"
              value={inventoryCapEnabled ? "enabled" : "disabled"}
              onChange={(e) => setInventoryCapEnabled(e.target.value === "enabled")}
            >
              <option value="disabled">Disabled (Service / Non-Inventory)</option>
              <option value="enabled">Enabled (Physical Stock)</option>
            </select>
          </div>
        </div>

        {bridgeError ? (
          <p className="alert alert-danger" role="alert">
            {bridgeError}
          </p>
        ) : null}
      </article>

      <article className="card cascade-reveal reveal-2">
        <div className="card-header">
          <div>
            <h3>7-Day Demand Forecast &amp; Stockout Risk</h3>
            <p className="muted">
              Estimates how many units you may sell over the next 7 days and alerts you if current stock could run
              low before restocking.
            </p>
          </div>
          <div className="action-row">
            {demandRes ? (
              <span
                className={
                  demandRes.status === "ok"
                    ? "status-pill status-active"
                    : demandRes.status === "insufficient_data"
                      ? "status-pill status-warning"
                      : "status-pill status-danger"
                }
              >
                FORECAST: {demandRes.status === "insufficient_data" ? "NEED MORE HISTORY" : demandRes.status.toUpperCase()}
              </span>
            ) : (
              <span className="status-pill status-idle">NOT RUN YET</span>
            )}
            {stockRes ? (
              <span
                className={
                  stockRes.status === "ok"
                    ? stockRes.risk_level === "high"
                      ? "status-pill status-danger"
                      : stockRes.risk_level === "medium"
                        ? "status-pill status-warning"
                        : "status-pill status-active"
                    : "status-pill status-idle"
                }
              >
                STOCKOUT RISK: {stockRes.status === "ok" ? stockRes.risk_level.toUpperCase() : stockRes.status.toUpperCase()}
              </span>
            ) : null}
          </div>
        </div>

        <TrendChart title="Daily Unit Demand (Actual vs. 7-Day Forecast)" unitLabel="units" points={demandChartPoints} />

        {demandRes ? (
          <>
            <div className="kpi-grid">
              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Forecast Coverage</span>
                  <span className="status-pill status-info">FORECAST</span>
                </div>
                <div className="kpi-value mono">{demandRes.horizon_days} Days Ahead</div>
                <div className="kpi-meta">Built from {demandRes.observed_days} days of actual sales history</div>
              </div>
              {stockRes ? (
                <div className="kpi-card">
                  <div className="kpi-label">
                    <span>Suggested Restock</span>
                    <span className="status-pill status-warning">OWNER APPROVAL</span>
                  </div>
                  <div className="kpi-value mono">
                    {stockRes.suggested_reorder_quantity !== null ? `${stockRes.suggested_reorder_quantity} units` : "N/A"}
                  </div>
                  <div className="kpi-meta">
                    {stockRes.limitations[0] ?? "Suggested restock is a guide and always requires owner approval."}
                  </div>
                </div>
              ) : null}
            </div>

            <details className="formula-disclosure">
              <summary>Technical model &amp; accuracy details</summary>
              <div className="formula-body">
                <span className="formula-code">Selected model: {demandRes.model_version ?? "none"}</span>
                {demandRes.evaluation ? (
                  <>
                    <span className="formula-code">
                      Baseline MAE: {demandRes.evaluation.baseline.mae.toFixed(2)} vs. Candidate MAE:{" "}
                      {demandRes.evaluation.candidate.mae.toFixed(2)}
                    </span>
                    <span>{demandRes.evaluation.selection_reason}</span>
                  </>
                ) : (
                  <span>More historical sales days are needed before holdout accuracy can be measured.</span>
                )}
              </div>
            </details>
          </>
        ) : null}

        {demandRes && demandRes.limitations.length > 0 ? (
          <p className="alert alert-warning" role="note">
            Note: {demandRes.limitations.join(" | ")}
          </p>
        ) : null}
      </article>

      <article className="card cascade-reveal reveal-3">
        <div className="card-header">
          <div>
            <h3>14-Day Cash-Flow Forecast</h3>
            <p className="muted">
              Projects your daily net cash flow over the next two weeks from your past ledger entries so you can plan
              ahead for supplier bills and operating costs.
            </p>
          </div>
          {cashflowRes ? (
            <span
              className={
                cashflowRes.status === "ok"
                  ? "status-pill status-active"
                  : cashflowRes.status === "insufficient_data"
                    ? "status-pill status-warning"
                    : "status-pill status-danger"
              }
            >
              FORECAST: {cashflowRes.status === "insufficient_data" ? "NEED MORE HISTORY" : cashflowRes.status.toUpperCase()}
            </span>
          ) : (
            <span className="status-pill status-idle">NOT RUN YET</span>
          )}
        </div>

        <TrendChart
          title={`Daily Net Cash Flow (Actual vs. 14-Day Forecast, ${tenant.currency})`}
          unitLabel={tenant.currency}
          points={cashflowChartPoints}
        />

        {cashflowRes ? (
          <>
            <details className="formula-disclosure">
              <summary>Technical model &amp; accuracy details</summary>
              <div className="formula-body">
                <span className="formula-code">
                  Model: {cashflowRes.model_version ?? "none"} | Observed days: {cashflowRes.observed_days} | Coverage:{" "}
                  {(cashflowRes.coverage_ratio * 100).toFixed(0)}%
                </span>
                {cashflowRes.evaluation ? (
                  <>
                    <span className="formula-code">
                      Baseline Net MAE: {cashflowRes.evaluation.baseline.net_mae.toFixed(2)} vs. Candidate Net MAE:{" "}
                      {cashflowRes.evaluation.candidate.net_mae.toFixed(2)}
                    </span>
                    <span>{cashflowRes.evaluation.selection_reason}</span>
                  </>
                ) : (
                  <span>More daily cash-flow history is required to score chronological forecast accuracy.</span>
                )}
              </div>
            </details>

            {cashflowRes.limitations.length > 0 ? (
              <p className="alert alert-warning" role="note">
                Note: {cashflowRes.limitations.join(" | ")}
              </p>
            ) : null}
          </>
        ) : null}
      </article>

      <div className="workspace-columns">
        <article className="card card-dense cascade-reveal reveal-4">
          <div className="card-header">
            <div>
              <h3>Unusual Transactions to Review</h3>
              <p className="muted">
                Flags transactions that stand out from your normal spending or income patterns so you can double-check
                them yourself.
              </p>
            </div>
            <span className="status-pill status-warning">For Review</span>
          </div>
          <p className="alert alert-info" role="note">
            {anomalyRes?.disclaimer ??
              "Flagged transactions are strictly for human review and are never treated as automatic fraud or accounting errors."}
          </p>

          {!anomalyRes ? (
            <div className="empty-state">
              Click Run Forecasts &amp; Checks above to scan your transactions for unusual amounts.
            </div>
          ) : anomalyRes.status === "insufficient_data" ? (
            <div className="empty-state">Not enough history yet: {anomalyRes.limitations.join(" ")}</div>
          ) : anomalyRes.candidates.length === 0 ? (
            <div className="empty-state">
              No unusual transactions found across {anomalyRes.evaluated_transactions} checked entries.
            </div>
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Date</th>
                    <th>Reason</th>
                    <th className="num">Amount ({tenant.currency})</th>
                    <th className="num">Typical Amount</th>
                  </tr>
                </thead>
                <tbody>
                  {anomalyRes.candidates.map((c) => (
                    <tr key={`${c.transaction_id}-${c.reason_code}`}>
                      <td className="mono">{c.occurred_date}</td>
                      <td>
                        <span className="status-pill status-warning">{c.reason_code}</span>
                      </td>
                      <td className="num">{c.amount.toFixed(2)}</td>
                      <td className="num">{c.peer_median.toFixed(2)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </article>

        <article className="card cascade-reveal reveal-5">
          <div className="card-header">
            <div>
              <h3>Business Pattern Shift &amp; Model Health</h3>
              <p className="muted">
                Checks whether your recent transaction sizes have shifted sharply compared to earlier periods so you
                know when forecasts may need refreshing.
              </p>
            </div>
            <span className="status-pill status-idle">SAFEGUARDED</span>
          </div>

          {!driftRes ? (
            <div className="empty-state">
              Click Run Forecasts &amp; Checks above to see if recent business patterns have shifted from earlier
              weeks.
            </div>
          ) : (
            <div className="status-column">
              <div className="action-row">
                <span
                  className={
                    driftRes.severity === "none"
                      ? "status-pill status-active"
                      : driftRes.severity === "critical"
                        ? "status-pill status-danger"
                        : "status-pill status-warning"
                  }
                >
                  PATTERN SHIFT: {driftRes.severity.toUpperCase()}
                </span>
                <span className="status-pill status-info">MANUAL PROMOTION ONLY</span>
              </div>

              <p className="def-description">{driftRes.recommended_action}</p>

              <details className="formula-disclosure">
                <summary>Technical drift metrics (PSI &amp; z-shift)</summary>
                <div className="formula-body">
                  <span className="formula-code">Feature checked: {driftRes.feature_or_target_name}</span>
                  <span className="formula-code">
                    PSI={driftRes.psi !== null ? driftRes.psi.toFixed(4) : "insufficient_data"} | z-shift=
                    {driftRes.mean_z_shift !== null ? driftRes.mean_z_shift.toFixed(4) : "insufficient_data"}
                  </span>
                  <span className="formula-code">
                    Earlier window: {driftRes.reference_valid_count} entries | Recent window:{" "}
                    {driftRes.current_valid_count} entries
                  </span>
                </div>
              </details>
            </div>
          )}

          {rollbackMsg ? (
            <p className="alert alert-info" role="status">
              {rollbackMsg}
            </p>
          ) : null}

          {modelVersions.length > 0 ? (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Version</th>
                    <th>Status</th>
                    <th>Action</th>
                  </tr>
                </thead>
                <tbody>
                  {modelVersions.map((mv) => (
                    <tr key={mv.id}>
                      <td className="mono">{mv.version}</td>
                      <td>
                        <span
                          className={
                            mv.lifecycle_status === "production"
                              ? "status-pill status-active"
                              : mv.lifecycle_status === "rolled_back"
                                ? "status-pill status-warning"
                                : "status-pill status-idle"
                          }
                        >
                          {mv.lifecycle_status.toUpperCase()}
                        </span>
                      </td>
                      <td>
                        {canManageModels &&
                        mv.lifecycle_status === "production" &&
                        mv.rollback_target_version_id ? (
                          <button
                            type="button"
                            className="btn-secondary"
                            onClick={() => void handleRollback(mv.id)}
                          >
                            Roll Back
                          </button>
                        ) : (
                          <span className="kpi-meta">No rollback needed</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            <p className="kpi-meta">No custom model versions registered for this business yet.</p>
          )}
        </article>
      </div>
    </section>
  );
}
