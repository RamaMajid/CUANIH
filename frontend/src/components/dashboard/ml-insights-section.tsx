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
  listProducts,
  listSales,
  Product,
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
    void loadOperationalData();
  }, [loadOperationalData]);

  // Aggregate daily demand history for the selected product from actual tenant sales.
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

  // Aggregate daily income & expense from actual tenant financial transactions.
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

    // Split transaction amounts chronologically into earlier (reference) vs recent (current) for numeric drift.
    const sortedAmounts = transactions
      .slice()
      .sort((a, b) => a.occurred_at.localeCompare(b.occurred_at))
      .map((t) => Number(t.amount))
      .filter((v) => Number.isFinite(v) && v >= 0);
    const mid = Math.max(1, Math.floor(sortedAmounts.length / 2));
    const refVals = sortedAmounts.slice(0, mid);
    const curVals = sortedAmounts.slice(mid);

    const [dRes, stRes, cfRes, anRes, drRes] = await Promise.all([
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

  if (!canReadAnalytics) {
    return (
      <section aria-labelledby="ml-heading" className="card">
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
      <div className="provenance-strip" role="note">
        <strong>Model Transparency Rules:</strong>
        <span className="status-pill status-info">BASELINE COMPARED</span>
        <span className="status-pill status-warning">INSUFFICIENT DATA REPORTED HONESTLY</span>
        <span className="status-pill status-idle">AUTO-PROMOTION BLOCKED</span>
      </div>

      <article className="card">
        <div className="card-header">
          <div>
            <h2 id="ml-heading">ML Insights, Anomaly Review &amp; Drift Monitor</h2>
            <p className="muted">
              Evaluated through the Go Core API bridge to the local Python ML Engine using verified tenant records (
              <span className="mono">{dailyDemandHistory.length}</span> demand days,{" "}
              <span className="mono">{dailyCashflowHistory.length}</span> cash-flow days,{" "}
              <span className="mono">{transactions.length}</span> transactions).
            </p>
          </div>
          <button
            type="button"
            className="btn-primary"
            disabled={running || loadingSource}
            onClick={() => void handleRunIntelligenceSuite()}
          >
            {running ? "Running ML Evaluations..." : "Run ML Evaluations"}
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

      {/* 1. Demand Forecast & Stockout Risk */}
      <article className="card">
        <div className="card-header">
          <h3>Demand Forecast &amp; Stockout Risk</h3>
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
                FORECAST: {demandRes.status.toUpperCase()}
              </span>
            ) : (
              <span className="status-pill status-idle">NOT EVALUATED YET</span>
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
          <div className="kpi-grid">
            <div className="kpi-card">
              <div className="kpi-label">
                <span>Selected Model</span>
                <span className="status-pill status-info">FORECAST</span>
              </div>
              <div className="kpi-value mono">{demandRes.model_version ?? "none"}</div>
              <div className="kpi-meta">
                Horizon: {demandRes.horizon_days}d | Observed: {demandRes.observed_days}d
              </div>
            </div>
            {demandRes.evaluation ? (
              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Baseline vs. Candidate MAE</span>
                  <span className="status-pill status-active">HOLDOUT</span>
                </div>
                <div className="kpi-value mono">
                  {demandRes.evaluation.baseline.mae.toFixed(2)} vs. {demandRes.evaluation.candidate.mae.toFixed(2)}
                </div>
                <div className="kpi-meta">{demandRes.evaluation.selection_reason}</div>
              </div>
            ) : null}
            {stockRes ? (
              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Reorder Guidance</span>
                  <span className="status-pill status-warning">APPROVAL REQUIRED</span>
                </div>
                <div className="kpi-value mono">
                  {stockRes.suggested_reorder_quantity !== null ? `${stockRes.suggested_reorder_quantity} units` : "N/A"}
                </div>
                <div className="kpi-meta">
                  {stockRes.limitations[0] ?? "Suggested reorder requires explicit owner approval."}
                </div>
              </div>
            ) : null}
          </div>
        ) : null}

        {demandRes && demandRes.limitations.length > 0 ? (
          <p className="alert alert-warning" role="note">
            Limitations: {demandRes.limitations.join(" | ")}
          </p>
        ) : null}
      </article>

      {/* 2. Cash-Flow Forecast */}
      <article className="card">
        <div className="card-header">
          <h3>Cash-Flow Forecast (14-Day Horizon)</h3>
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
              FORECAST: {cashflowRes.status.toUpperCase()}
            </span>
          ) : (
            <span className="status-pill status-idle">NOT EVALUATED YET</span>
          )}
        </div>

        <TrendChart
          title={`Daily Net Cash Flow (Actual vs. 14-Day Forecast, ${tenant.currency})`}
          unitLabel={tenant.currency}
          points={cashflowChartPoints}
        />

        {cashflowRes ? (
          <>
            {cashflowRes.evaluation ? (
              <div className="kpi-grid">
                <div className="kpi-card">
                  <div className="kpi-label">
                    <span>Model Version</span>
                    <span className="status-pill status-info">FORECAST</span>
                  </div>
                  <div className="kpi-value mono">{cashflowRes.model_version ?? "none"}</div>
                  <div className="kpi-meta">
                    Observed days: {cashflowRes.observed_days} | Coverage:{" "}
                    {(cashflowRes.coverage_ratio * 100).toFixed(0)}%
                  </div>
                </div>
                <div className="kpi-card">
                  <div className="kpi-label">
                    <span>Baseline vs. Candidate Net MAE</span>
                    <span className="status-pill status-active">CHRONOLOGICAL</span>
                  </div>
                  <div className="kpi-value mono">
                    {cashflowRes.evaluation.baseline.net_mae.toFixed(2)} vs.{" "}
                    {cashflowRes.evaluation.candidate.net_mae.toFixed(2)}
                  </div>
                  <div className="kpi-meta">{cashflowRes.evaluation.selection_reason}</div>
                </div>
              </div>
            ) : null}

            {cashflowRes.limitations.length > 0 ? (
              <p className="alert alert-warning" role="note">
                Limitations: {cashflowRes.limitations.join(" | ")}
              </p>
            ) : null}
          </>
        ) : null}
      </article>

      {/* 3. Anomaly Candidates & 4. ModelOps Drift */}
      <div className="workspace-columns">
        <article className="card">
          <div className="card-header">
            <h3>Financial Anomaly Candidates</h3>
            <span className="status-pill status-warning">HUMAN REVIEW ONLY</span>
          </div>
          <p className="alert alert-info" role="note">
            {anomalyRes?.disclaimer ??
              "Statistical anomaly candidates are flagged strictly for human review and are never definitive fraud or accounting error determinations."}
          </p>

          {!anomalyRes ? (
            <div className="empty-state">Run ML Evaluations above to screen tenant transactions for reviewable outliers.</div>
          ) : anomalyRes.status === "insufficient_data" ? (
            <div className="empty-state">
              INSUFFICIENT DATA: {anomalyRes.limitations.join(" ")}
            </div>
          ) : anomalyRes.candidates.length === 0 ? (
            <div className="empty-state">
              No statistical anomaly candidates detected across {anomalyRes.evaluated_transactions} evaluated
              transactions ({anomalyRes.model_version}).
            </div>
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Date</th>
                    <th>Reason</th>
                    <th className="num">Amount ({tenant.currency})</th>
                    <th className="num">Peer Median</th>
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

        <article className="card">
          <div className="card-header">
            <h3>ModelOps Governance &amp; Numeric Drift</h3>
            <span className="status-pill status-idle">AUTO-PROMOTION BLOCKED</span>
          </div>

          {!driftRes ? (
            <div className="empty-state">
              Run ML Evaluations above to compute Population Stability Index (PSI), mean z-shift, and missing-rate
              delta on recent tenant transaction distributions.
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
                  DRIFT: {driftRes.severity.toUpperCase()}
                </span>
                <span className="status-pill status-info">POSTGRES REGISTRY PERSISTED</span>
              </div>

              <dl className="kv-list">
                <div>
                  <dt>Feature / Target Checked</dt>
                  <dd className="mono">{driftRes.feature_or_target_name}</dd>
                </div>
                <div>
                  <dt>PSI / Mean Z-Shift</dt>
                  <dd className="mono">
                    PSI={driftRes.psi !== null ? driftRes.psi.toFixed(4) : "insufficient_data"} | z=
                    {driftRes.mean_z_shift !== null ? driftRes.mean_z_shift.toFixed(4) : "insufficient_data"}
                  </dd>
                </div>
                <div>
                  <dt>Window Coverage (Reference vs. Current)</dt>
                  <dd className="mono">
                    {driftRes.reference_valid_count} vs. {driftRes.current_valid_count} observations
                  </dd>
                </div>
                <div>
                  <dt>Recommended Operator Action</dt>
                  <dd>{driftRes.recommended_action}</dd>
                </div>
              </dl>
            </div>
          )}
        </article>
      </div>
    </section>
  );
}

