"use client";

import { useCallback, useEffect, useMemo, useState } from "react";

import { AnimatedNumber } from "@/components/ui/animated-number";
import {
  CashFlowSummaryResponse,
  fetchCashFlowSummary,
  FinanceTransaction,
  listDatasets,
  listFinanceTransactions,
  listProducts,
  listSales,
  listScenarios,
  MetricDefinition,
  TenantContextResponse,
} from "@/lib/api-client";

import type { SectionId } from "./dashboard-shell";
import { ChartDataPoint, TrendChart } from "./trend-chart";

interface OverviewSectionProps {
  tenant: TenantContextResponse;
  startDate: string;
  endDate: string;
  onDateRangeChange: (start: string, end: string) => void;
  onNavigate?: (tab: SectionId) => void;
}

interface SnapshotState {
  loading: boolean;
  error: string | null;
  cashflow: CashFlowSummaryResponse | null;
  transactions: FinanceTransaction[];
  productCount: number;
  saleCount: number;
  pendingScenarios: number;
  datasetCount: number;
  demoDatasetCount: number;
}

interface FriendlyMetricCopy {
  title: string;
  category: string;
  badgeClass: string;
  summary: string;
}

const FRIENDLY_METRIC_MAP: Record<string, FriendlyMetricCopy> = {
  total_income: {
    title: "Total Income",
    category: "INFLOW",
    badgeClass: "status-pill status-active",
    summary: "Money received from completed sales and other business inflows during the selected period.",
  },
  total_expense: {
    title: "Total Expense",
    category: "OUTFLOW",
    badgeClass: "status-pill status-warning",
    summary: "Money spent on inventory, operating costs, and other business outflows during the selected period.",
  },
  net_cash_flow: {
    title: "Net Cash Flow",
    category: "SUMMARY",
    badgeClass: "status-pill status-info",
    summary: "The difference between your total income and total expenses for the selected period.",
  },
  account_closing_balance: {
    title: "Closing Balance",
    category: "BALANCE",
    badgeClass: "status-pill status-idle",
    summary: "Your reconciled cash position after applying period inflows and outflows to opening account balances.",
  },
  closing_balance: {
    title: "Closing Balance",
    category: "BALANCE",
    badgeClass: "status-pill status-idle",
    summary: "Your reconciled cash position after applying period inflows and outflows to opening account balances.",
  },
};

function describeMetric(def: MetricDefinition): FriendlyMetricCopy {
  const known = FRIENDLY_METRIC_MAP[def.key];
  if (known) {
    return known;
  }
  return {
    title: def.label,
    category: "METRIC",
    badgeClass: "status-pill status-idle",
    summary: "Verified business figure computed deterministically from your tenant ledger.",
  };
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
  onNavigate,
}: OverviewSectionProps) {
  const [state, setState] = useState<SnapshotState>({
    loading: true,
    error: null,
    cashflow: null,
    transactions: [],
    productCount: 0,
    saleCount: 0,
    pendingScenarios: 0,
    datasetCount: 0,
    demoDatasetCount: 0,
  });

  const loadSnapshot = useCallback(async () => {
    setState((prev) => ({ ...prev, loading: true, error: null }));
    const [cfRes, txRes, prodRes, saleRes, scRes, dsRes] = await Promise.all([
      fetchCashFlowSummary(tenant.tenant_id, startDate, endDate),
      listFinanceTransactions(tenant.tenant_id),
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
      transactions: txRes.ok ? txRes.data.items : [],
      productCount: prodRes.ok ? prodRes.data.total : 0,
      saleCount: saleRes.ok ? saleRes.data.total : 0,
      pendingScenarios: scenarios.filter((s) => s.approval_status === "pending_approval").length,
      datasetCount: dsRes.ok ? dsRes.data.total : 0,
      demoDatasetCount: datasets.filter((d) => d.data_origin === "demo").length,
    });
  }, [tenant.tenant_id, startDate, endDate]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadSnapshot();
    });
    return () => {
      cancelled = true;
    };
  }, [loadSnapshot]);

  const cashflowTrendPoints: ChartDataPoint[] = useMemo(() => {
    const byDate = new Map<string, number>();
    for (const tx of state.transactions) {
      const dateStr = tx.occurred_at.slice(0, 10);
      if (dateStr < startDate || dateStr > endDate) {
        continue;
      }
      const amt = Number(tx.amount);
      if (!Number.isFinite(amt)) {
        continue;
      }
      const signed = tx.direction === "income" ? amt : -amt;
      byDate.set(dateStr, (byDate.get(dateStr) ?? 0) + signed);
    }
    return Array.from(byDate.entries())
      .sort(([a], [b]) => a.localeCompare(b))
      .slice(-14)
      .map(([date, net]) => ({
        label: date.slice(5),
        value: net,
        kind: "actual" as const,
      }));
  }, [state.transactions, startDate, endDate]);

  const cf = state.cashflow;

  return (
    <section aria-labelledby="overview-heading" className="main-grid">
      {/* Row 1: Operational Controls & Compact Provenance Legend */}
      <article className="card cascade-reveal reveal-0">
        <div className="card-header">
          <div>
            <h2 id="overview-heading">Operational &amp; Cash-Flow Overview</h2>
            <p className="muted">
              Timezone: <span className="mono">{tenant.timezone}</span> | Currency:{" "}
              <span className="mono">{tenant.currency}</span> | Role:{" "}
              <span className="mono">{tenant.role}</span>
            </p>
          </div>
          <div className="action-row">
            <span className="date-field-inline">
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
            </span>
            <span className="date-field-inline">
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
            </span>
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

        <div className="action-row" role="note" aria-label="Data provenance legend">
          <span className="stage-tag">Data labels:</span>
          <span className="status-pill status-active">ACTUAL: Verified Ledger</span>
          <span className="status-pill status-info">ESTIMATE: Rule-Based</span>
          <span className="status-pill status-warning">FORECAST: Projection</span>
          <span className="status-pill status-idle">DEMO: Non-Production</span>
        </div>

        {state.error ? (
          <p className="alert alert-danger" role="alert">
            {state.error}
          </p>
        ) : null}
      </article>

      {state.loading && !cf ? (
        <div className="empty-state" role="status">
          Loading verified tenant ledger and operational metrics...
        </div>
      ) : cf ? (
        <>
          {/* Row 2: 12-Column Primary KPI Bento Grid */}
          <div className="bento-grid-12">
            <article className="kpi-card kpi-highlight bento-span-6 cascade-reveal reveal-1">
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
              <div className="kpi-value kpi-value-hero">
                <AnimatedNumber
                  value={cf.net_cash_flow}
                  prefix={`${cf.currency_code} `}
                  decimals={2}
                  durationMs={680}
                />
              </div>
              <div className="kpi-meta">
                Closing balance: <span className="mono">{formatMoney(cf.reconciliation.total_closing_balance, cf.currency_code)}</span>{" "}
                | Range: <span className="mono">{cf.window.from_date}</span> to{" "}
                <span className="mono">{cf.window.to_date}</span>
              </div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-2">
              <div className="kpi-label">
                <span>Total Income</span>
                <span className="status-pill status-active">ACTUAL</span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber
                  value={cf.total_income}
                  prefix={`${cf.currency_code} `}
                  decimals={2}
                  durationMs={620}
                />
              </div>
              <div className="kpi-meta">Verified inflows for selected period</div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-3">
              <div className="kpi-label">
                <span>Total Expense</span>
                <span className="status-pill status-warning">ACTUAL</span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber
                  value={cf.total_expense}
                  prefix={`${cf.currency_code} `}
                  decimals={2}
                  durationMs={620}
                />
              </div>
              <div className="kpi-meta">
                Recorded transactions: <span className="mono">{cf.transaction_count}</span>
              </div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-4">
              <div className="kpi-label">
                <span>Catalog Items</span>
                <span className="status-pill status-info">ACTUAL</span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber value={state.productCount} suffix=" SKUs" durationMs={520} />
              </div>
              <div className="kpi-meta">Active products &amp; services</div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-4">
              <div className="kpi-label">
                <span>Recorded Sales</span>
                <span className="status-pill status-active">ACTUAL</span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber value={state.saleCount} suffix=" Orders" durationMs={520} />
              </div>
              <div className="kpi-meta">Manual &amp; imported commerce sales</div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-5">
              <div className="kpi-label">
                <span>Import Datasets</span>
                <span className="status-pill status-idle">QUALITY GATED</span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber value={state.datasetCount} suffix=" Sets" durationMs={520} />
              </div>
              <div className="kpi-meta">
                {state.demoDatasetCount > 0
                  ? `${state.demoDatasetCount} marked DEMO`
                  : "No demo datasets active"}
              </div>
            </article>

            <article className="kpi-card bento-span-3 cascade-reveal reveal-5">
              <div className="kpi-label">
                <span>Pending Scenarios</span>
                <span
                  className={
                    state.pendingScenarios > 0 ? "status-pill status-warning" : "status-pill status-active"
                  }
                >
                  {state.pendingScenarios > 0 ? "NEEDS REVIEW" : "CLEAR"}
                </span>
              </div>
              <div className="kpi-value">
                <AnimatedNumber value={state.pendingScenarios} suffix=" Pending" durationMs={520} />
              </div>
              <div className="kpi-meta">Owner approval required before action</div>
            </article>
          </div>

          {/* Row 3: 8:4 Asymmetric Bento Split (Trend Chart + Quick Actions & Freshness) */}
          <div className="bento-grid-12">
            <article className="card bento-span-8 cascade-reveal reveal-6">
              <div className="card-header">
                <div>
                  <h3>Daily Net Cash-Flow Trend</h3>
                  <p className="muted">
                    Plotted strictly from verified financial transactions between{" "}
                    <span className="mono">{cf.window.from_date}</span> and{" "}
                    <span className="mono">{cf.window.to_date}</span>.
                  </p>
                </div>
                <span className="status-pill status-active">ACTUAL</span>
              </div>

              {cashflowTrendPoints.length === 0 ? (
                <div className="empty-state">
                  No financial transactions recorded for <span className="mono">{cf.window.from_date}</span> to{" "}
                  <span className="mono">{cf.window.to_date}</span>. Record entries in the Finance tab or import a CSV
                  to populate live trends. CUANIH never invents sample figures.
                </div>
              ) : (
                <TrendChart
                  title={`Net Cash Flow (${cf.currency_code})`}
                  unitLabel={cf.currency_code}
                  points={cashflowTrendPoints}
                />
              )}
            </article>

            <article className="card bento-span-4 cascade-reveal reveal-6">
              <div className="card-header">
                <h3>Quick Actions</h3>
                <span className="status-pill status-info">WORKSPACE</span>
              </div>

              {onNavigate ? (
                <div className="quick-actions-grid">
                  <button
                    type="button"
                    className="quick-action-btn"
                    onClick={() => onNavigate("commerce")}
                  >
                    <span>Record Sale or Catalog Item</span>
                    <span className="stage-tag">Commerce</span>
                  </button>
                  <button
                    type="button"
                    className="quick-action-btn"
                    onClick={() => onNavigate("finance")}
                  >
                    <span>Log Income or Expense</span>
                    <span className="stage-tag">Finance</span>
                  </button>
                  <button
                    type="button"
                    className="quick-action-btn"
                    onClick={() => onNavigate("imports")}
                  >
                    <span>Import Validated CSV</span>
                    <span className="stage-tag">Imports</span>
                  </button>
                  <button
                    type="button"
                    className="quick-action-btn"
                    onClick={() => onNavigate("analyst")}
                  >
                    <span>Ask Local AI Analyst</span>
                    <span className="stage-tag">AI Analyst</span>
                  </button>
                </div>
              ) : null}

              <dl className="kv-list">
                <div>
                  <dt>Reconciliation Status</dt>
                  <dd>
                    {cf.reconciliation.balanced
                      ? "All accounts balanced with zero discrepancy"
                      : `Discrepancy detected: ${cf.reconciliation.discrepancy}`}
                  </dd>
                </div>
                <div>
                  <dt>Server Freshness (UTC)</dt>
                  <dd className="mono">{tenant.server_time_utc.slice(0, 19).replace("T", " ")} UTC</dd>
                </div>
              </dl>
            </article>
          </div>

          {/* Row 4: 2x2 Friendly Metric Definitions with Progressive Technical Formula Disclosure */}
          <article className="card cascade-reveal reveal-7">
            <div className="card-header">
              <div>
                <h3>How Your Numbers Are Calculated</h3>
                <p className="muted">
                  Plain-language business explanations by default. Expand any card to inspect the exact backend
                  formula and precision rules.
                </p>
              </div>
              <span className="status-pill status-info">TRANSPARENCY</span>
            </div>

            <div className="bento-definitions-grid">
              {cf.metric_definitions.map((def) => {
                const friendly = describeMetric(def);
                return (
                  <div key={def.key} className="def-card">
                    <div className="card-header">
                      <h4>{friendly.title}</h4>
                      <span className={friendly.badgeClass}>{friendly.category}</span>
                    </div>
                    <p className="def-description">{friendly.summary}</p>
                    <details className="formula-disclosure">
                      <summary>Technical formula</summary>
                      <div className="formula-body">
                        <span className="formula-code">{def.formula}</span>
                        <span>{def.rules}</span>
                        <span className="mono">
                          Unit: {def.unit} | Window: {cf.window.from_date} to {cf.window.to_date} ({cf.window.timezone})
                        </span>
                      </div>
                    </details>
                  </div>
                );
              })}
            </div>
          </article>
        </>
      ) : null}
    </section>
  );
}
