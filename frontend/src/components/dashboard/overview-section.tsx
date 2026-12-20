"use client";

import { useCallback, useEffect, useState } from "react";

import {
  CashFlowSummaryResponse,
  fetchCashFlowSummary,
  listDatasets,
  listProducts,
  listSales,
  listScenarios,
  TenantContextResponse,
} from "@/lib/api-client";

interface OverviewSectionProps {
  tenant: TenantContextResponse;
  startDate: string;
  endDate: string;
  onDateRangeChange: (start: string, end: string) => void;
}

interface SnapshotState {
  loading: boolean;
  error: string | null;
  cashflow: CashFlowSummaryResponse | null;
  productCount: number;
  saleCount: number;
  pendingScenarios: number;
  datasetCount: number;
  demoDatasetCount: number;
}

function formatMoney(amount: string, currency: string): string {
  const numeric = Number(amount);
  if (!Number.isFinite(numeric)) {
    return `${currency} ${amount}`;
  }
  return `${currency} ${numeric.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

export function OverviewSection({
  tenant,
  startDate,
  endDate,
  onDateRangeChange,
}: OverviewSectionProps) {
  const [state, setState] = useState<SnapshotState>({
    loading: true,
    error: null,
    cashflow: null,
    productCount: 0,
    saleCount: 0,
    pendingScenarios: 0,
    datasetCount: 0,
    demoDatasetCount: 0,
  });

  const loadSnapshot = useCallback(async () => {
    setState((prev) => ({ ...prev, loading: true, error: null }));
    const [cfRes, prodRes, saleRes, scRes, dsRes] = await Promise.all([
      fetchCashFlowSummary(tenant.tenant_id, startDate, endDate),
      listProducts(tenant.tenant_id),
      listSales(tenant.tenant_id),
      listScenarios(tenant.tenant_id),
      listDatasets(tenant.tenant_id),
    ]);

    if (!cfRes.ok) {
      setState((prev) => ({
        ...prev,
        loading: false,
        error: `${cfRes.error.code}: ${cfRes.error.message}`,
      }));
      return;
    }

    const scenarios = scRes.ok ? scRes.data.items : [];
    const datasets = dsRes.ok ? dsRes.data.items : [];

    setState({
      loading: false,
      error: null,
      cashflow: cfRes.data,
      productCount: prodRes.ok ? prodRes.data.total : 0,
      saleCount: saleRes.ok ? saleRes.data.total : 0,
      pendingScenarios: scenarios.filter((s) => s.approval_status === "pending_approval").length,
      datasetCount: dsRes.ok ? dsRes.data.total : 0,
      demoDatasetCount: datasets.filter((d) => d.data_origin === "demo").length,
    });
  }, [tenant.tenant_id, startDate, endDate]);

  useEffect(() => {
    void loadSnapshot();
  }, [loadSnapshot]);

  const cf = state.cashflow;

  return (
    <section aria-labelledby="overview-heading" className="main-grid">
      <div className="provenance-strip" role="note" aria-label="Data provenance legend">
        <strong>Data Provenance Labels:</strong>
        <span className="status-pill status-active">ACTUAL: Verified Ledger</span>
        <span className="status-pill status-info">ESTIMATE: Rule-Based</span>
        <span className="status-pill status-warning">FORECAST: Model Projection</span>
        <span className="status-pill status-idle">DEMO: Non-Production Sample</span>
      </div>

      <article className="card">
        <div className="card-header">
          <div>
            <h2 id="overview-heading">Operational &amp; Cash-Flow Overview</h2>
            <p className="muted">
              Tenant timezone: <span className="mono">{tenant.timezone}</span>, currency:{" "}
              <span className="mono">{tenant.currency}</span>, active role:{" "}
              <span className="mono">{tenant.role}</span>.
            </p>
          </div>
          <div className="action-row">
            <label htmlFor="overview-start" className="stage-tag">
              From
            </label>
            <input
              id="overview-start"
              type="date"
              className="tenant-select mono"
              value={startDate}
              onChange={(e) => onDateRangeChange(e.target.value, endDate)}
            />
            <label htmlFor="overview-end" className="stage-tag">
              To
            </label>
            <input
              id="overview-end"
              type="date"
              className="tenant-select mono"
              value={endDate}
              onChange={(e) => onDateRangeChange(startDate, e.target.value)}
            />
            <button
              type="button"
              className="btn-secondary"
              onClick={() => void loadSnapshot()}
              disabled={state.loading}
            >
              {state.loading ? "Refreshing..." : "Refresh Data"}
            </button>
          </div>
        </div>

        {state.error ? (
          <p className="alert alert-danger" role="alert">
            {state.error}
          </p>
        ) : null}

        {state.loading && !cf ? (
          <div className="empty-state" role="status">
            Loading deterministic tenant ledger and operational counts...
          </div>
        ) : cf ? (
          <>
            <div className="kpi-grid">
              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Total Income</span>
                  <span className="status-pill status-active">ACTUAL</span>
                </div>
                <div className="kpi-value">{formatMoney(cf.total_income, cf.currency_code)}</div>
                <div className="kpi-meta">
                  Range: <span className="mono">{cf.window.from_date}</span> to{" "}
                  <span className="mono">{cf.window.to_date}</span>
                </div>
              </div>

              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Total Expense</span>
                  <span className="status-pill status-active">ACTUAL</span>
                </div>
                <div className="kpi-value">{formatMoney(cf.total_expense, cf.currency_code)}</div>
                <div className="kpi-meta">
                  Recorded transactions: <span className="mono">{cf.transaction_count}</span>
                </div>
              </div>

              <div className="kpi-card kpi-highlight">
                <div className="kpi-label">
                  <span>Net Cash Flow</span>
                  <span
                    className={
                      cf.reconciliation.balanced ? "status-pill status-active" : "status-pill status-danger"
                    }
                  >
                    {cf.reconciliation.balanced ? "ACTUAL: RECONCILED" : "CHECK RECONCILIATION"}
                  </span>
                </div>
                <div className="kpi-value">{formatMoney(cf.net_cash_flow, cf.currency_code)}</div>
                <div className="kpi-meta">Deterministic backend decimal calculation</div>
              </div>

              <div className="kpi-card">
                <div className="kpi-label">
                  <span>Operational Footprint</span>
                  <span className="status-pill status-info">ACTUAL</span>
                </div>
                <div className="kpi-value">
                  {state.productCount} SKUs / {state.saleCount} Sales
                </div>
                <div className="kpi-meta">
                  Pending scenario approvals: <span className="mono">{state.pendingScenarios}</span>, Datasets:{" "}
                  <span className="mono">{state.datasetCount}</span>
                  {state.demoDatasetCount > 0 ? ` (${state.demoDatasetCount} DEMO)` : ""}
                </div>
              </div>
            </div>

            {cf.transaction_count === 0 ? (
              <div className="empty-state">
                No financial transactions recorded for <span className="mono">{cf.window.from_date}</span> to{" "}
                <span className="mono">{cf.window.to_date}</span>. Record entries in the Finance tab or import a CSV
                in Imports to populate live metrics. CUANIH never invents sample figures.
              </div>
            ) : null}

            <div className="card" style={{ padding: "16px", background: "var(--surface-subtle)" }}>
              <div className="card-header">
                <h3>Deterministic Metric Definitions</h3>
                <span className="status-pill status-info">TRANSPARENCY</span>
              </div>
              <dl className="kv-list">
                {cf.metric_definitions.map((def) => (
                  <div key={def.key}>
                    <dt className="mono">
                      {def.label} ({def.key})
                    </dt>
                    <dd>
                      <span className="mono">{def.formula}</span>: {def.rules}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
          </>
        ) : null}
      </article>
    </section>
  );
}

