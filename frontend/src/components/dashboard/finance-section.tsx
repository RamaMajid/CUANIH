"use client";

import { FormEvent, useCallback, useEffect, useMemo, useState } from "react";

import { AnimatedNumber } from "@/components/ui/animated-number";
import {
  CashFlowSummaryResponse,
  createFinanceAccount,
  createFinanceCategory,
  createFinanceTransaction,
  fetchCashFlowSummary,
  FinanceAccount,
  FinanceCategory,
  FinanceTransaction,
  listFinanceAccounts,
  listFinanceCategories,
  listFinanceTransactions,
  reverseFinanceTransaction,
  TenantContextResponse,
  updateFinanceAccount,
} from "@/lib/api-client";
import { downloadCsvFile } from "@/lib/csv-export";

interface FinanceSectionProps {
  tenant: TenantContextResponse;
  startDate: string;
  endDate: string;
}

export function FinanceSection({ tenant, startDate, endDate }: FinanceSectionProps) {
  const canWrite = tenant.permissions.includes("finance:write");

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  const [accounts, setAccounts] = useState<FinanceAccount[]>([]);
  const [categories, setCategories] = useState<FinanceCategory[]>([]);
  const [transactions, setTransactions] = useState<FinanceTransaction[]>([]);
  const [summary, setSummary] = useState<CashFlowSummaryResponse | null>(null);

  const [accName, setAccName] = useState("");
  const [accType, setAccType] = useState("cash");
  const [accOpening, setAccOpening] = useState("0.00");

  const [catName, setCatName] = useState("");
  const [catType, setCatType] = useState<"income" | "expense">("income");

  const [txAccountId, setTxAccountId] = useState("");
  const [txCategoryId, setTxCategoryId] = useState("");
  const [txDirection, setTxDirection] = useState<"income" | "expense">("income");
  const [txAmount, setTxAmount] = useState("");
  const [txDesc, setTxDesc] = useState("");

  // Transaction search, filter & pagination
  const [txSearch, setTxSearch] = useState("");
  const [txDirFilter, setTxDirFilter] = useState<"all" | "income" | "expense">("all");
  const [txPage, setTxPage] = useState(1);
  const [reversingId, setReversingId] = useState<string | null>(null);
  const TX_PAGE_SIZE = 10;

  // Inline edit state for financial accounts
  const [editingAccount, setEditingAccount] = useState<{
    id: string;
    name: string;
    account_type: string;
  } | null>(null);
  const [savingEditAccount, setSavingEditAccount] = useState(false);

  const loadFinance = useCallback(async () => {
    setLoading(true);
    setError(null);
    const [aRes, cRes, tRes, sRes] = await Promise.all([
      listFinanceAccounts(tenant.tenant_id),
      listFinanceCategories(tenant.tenant_id),
      listFinanceTransactions(tenant.tenant_id),
      fetchCashFlowSummary(tenant.tenant_id, startDate, endDate),
    ]);
    if (!aRes.ok || !cRes.ok || !tRes.ok || !sRes.ok) {
      const firstErr = !aRes.ok
        ? aRes.error
        : !cRes.ok
          ? cRes.error
          : !tRes.ok
            ? tRes.error
            : !sRes.ok
              ? sRes.error
              : null;
      setError(firstErr ? `${firstErr.code}: ${firstErr.message}` : "Failed to load finance data.");
      setLoading(false);
      return;
    }
    setAccounts(aRes.data.items);
    setCategories(cRes.data.items);
    setTransactions(tRes.data.items);
    setSummary(sRes.data);
    if (aRes.data.items.length > 0 && !txAccountId) {
      setTxAccountId(aRes.data.items[0].id);
    }
    if (cRes.data.items.length > 0 && !txCategoryId) {
      setTxCategoryId(cRes.data.items[0].id);
      setTxDirection(cRes.data.items[0].category_type);
    }
    setLoading(false);
  }, [tenant.tenant_id, startDate, endDate, txAccountId, txCategoryId]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadFinance();
    });
    return () => {
      cancelled = true;
    };
  }, [loadFinance]);

  async function handleAddAccount(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!accName.trim()) {
      setFeedback({ kind: "error", text: "Account name is required." });
      return;
    }
    const res = await createFinanceAccount(tenant.tenant_id, {
      name: accName.trim(),
      account_type: accType,
      currency_code: tenant.currency,
      opening_balance: accOpening.trim() || "0.00",
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setAccName("");
    setFeedback({ kind: "success", text: `Created account "${res.data.name}".` });
    await loadFinance();
  }

  async function handleAddCategory(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!catName.trim()) {
      setFeedback({ kind: "error", text: "Category name is required." });
      return;
    }
    const res = await createFinanceCategory(tenant.tenant_id, {
      name: catName.trim(),
      category_type: catType,
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setCatName("");
    setFeedback({ kind: "success", text: `Created ${res.data.category_type} category "${res.data.name}".` });
    await loadFinance();
  }

  async function handleAddTransaction(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!txAccountId || !txCategoryId || !txAmount.trim()) {
      setFeedback({ kind: "error", text: "Account, category, and positive decimal amount are required." });
      return;
    }
    const res = await createFinanceTransaction(tenant.tenant_id, {
      account_id: txAccountId,
      category_id: txCategoryId,
      direction: txDirection,
      amount: txAmount.trim(),
      currency_code: tenant.currency,
      source_type: "manual",
      description: txDesc.trim(),
    });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setTxAmount("");
    setTxDesc("");
    setFeedback({
      kind: "success",
      text: `Recorded ${res.data.direction} transaction (${res.data.amount} ${res.data.currency_code}).`,
    });
    await loadFinance();
  }

  async function handleReverseTx(tx: FinanceTransaction) {
    setFeedback(null);
    setReversingId(tx.id);
    const res = await reverseFinanceTransaction(tenant.tenant_id, tx.id, "Reversed in dashboard");
    setReversingId(null);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({
      kind: "success",
      text: `Created offsetting ${res.data.direction} reversal entry for ${res.data.amount} ${res.data.currency_code}.`,
    });
    await loadFinance();
  }

  async function handleSaveEditAccount(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!editingAccount) return;
    setFeedback(null);
    if (!editingAccount.name.trim()) {
      setFeedback({ kind: "error", text: "Account name cannot be empty." });
      return;
    }
    setSavingEditAccount(true);
    const res = await updateFinanceAccount(tenant.tenant_id, editingAccount.id, {
      name: editingAccount.name.trim(),
      account_type: editingAccount.account_type,
    });
    setSavingEditAccount(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setEditingAccount(null);
    setFeedback({ kind: "success", text: `Updated account "${res.data.name}".` });
    await loadFinance();
  }

  async function handleToggleAccountStatus(account: FinanceAccount) {
    setFeedback(null);
    const nextStatus: "active" | "archived" = account.status === "archived" ? "active" : "archived";
    const res = await updateFinanceAccount(tenant.tenant_id, account.id, { status: nextStatus });
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Updated account "${account.name}" to ${nextStatus}.` });
    await loadFinance();
  }

  const filteredTransactions = useMemo(() => {
    const q = txSearch.trim().toLowerCase();
    return transactions.filter((t) => {
      if (txDirFilter !== "all" && t.direction !== txDirFilter) return false;
      if (!q) return true;
      return (
        (t.description || "").toLowerCase().includes(q) ||
        t.occurred_at.toLowerCase().includes(q) ||
        t.amount.toLowerCase().includes(q)
      );
    });
  }, [transactions, txSearch, txDirFilter]);

  const totalTxPages = Math.max(1, Math.ceil(filteredTransactions.length / TX_PAGE_SIZE));
  const safeTxPage = Math.min(txPage, totalTxPages);
  const pagedTransactions = filteredTransactions.slice(
    (safeTxPage - 1) * TX_PAGE_SIZE,
    safeTxPage * TX_PAGE_SIZE,
  );

  const matchingCategories = categories.filter((c) => c.category_type === txDirection);

  return (
    <section aria-labelledby="finance-heading" className="main-grid">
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

      {summary ? (
        <div className="bento-grid-12">
          <div className="kpi-card kpi-highlight bento-span-4 cascade-reveal reveal-0">
            <div className="kpi-label">
              <span>Net Cash Flow</span>
              <span
                className={
                  summary.reconciliation.balanced ? "status-pill status-active" : "status-pill status-danger"
                }
              >
                {summary.reconciliation.balanced ? "RECONCILED" : "CHECK LEDGER"}
              </span>
            </div>
            <div className="kpi-value">
              <AnimatedNumber
                value={summary.net_cash_flow}
                prefix={`${summary.currency_code} `}
                decimals={2}
                durationMs={640}
              />
            </div>
            <div className="kpi-meta">
              Period: <span className="mono">{startDate}</span> to <span className="mono">{endDate}</span>
            </div>
          </div>

          <div className="kpi-card bento-span-4 cascade-reveal reveal-1">
            <div className="kpi-label">
              <span>Total Income</span>
              <span className="status-pill status-active">ACTUAL</span>
            </div>
            <div className="kpi-value">
              <AnimatedNumber
                value={summary.total_income}
                prefix={`${summary.currency_code} `}
                decimals={2}
                durationMs={600}
              />
            </div>
            <div className="kpi-meta">Verified inflows in {summary.currency_code}</div>
          </div>

          <div className="kpi-card bento-span-4 cascade-reveal reveal-2">
            <div className="kpi-label">
              <span>Total Expense</span>
              <span className="status-pill status-active">ACTUAL</span>
            </div>
            <div className="kpi-value">
              <AnimatedNumber
                value={summary.total_expense}
                prefix={`${summary.currency_code} `}
                decimals={2}
                durationMs={600}
              />
            </div>
            <div className="kpi-meta">
              Transactions: <span className="mono">{summary.transaction_count}</span>
            </div>
          </div>
        </div>
      ) : null}

      <article className="card card-dense cascade-reveal reveal-3">
        <div className="card-header">
          <div>
            <h2 id="finance-heading">
              Account Balances &amp; Reconciliation ({startDate} to {endDate})
            </h2>
            <p className="muted">
              Track your cash, bank, and e-wallet accounts in {tenant.currency}. CUANIH checks that each account&apos;s
              starting balance plus income minus expenses matches its closing balance.
            </p>
          </div>
          {summary ? (
            <span
              className={
                summary.reconciliation.balanced ? "status-pill status-active" : "status-pill status-danger"
              }
            >
              {summary.reconciliation.balanced ? "ACTUAL: BALANCED" : "NEEDS CHECK"}
            </span>
          ) : null}
        </div>

        <details className="formula-disclosure">
          <summary>How account reconciliation works</summary>
          <div className="formula-body">
            <span>
              Each account starts from its opening balance plus earlier net activity, adds income recorded in this
              period, and subtracts period expenses. When all accounts match your overall net cash flow with zero
              discrepancy, your ledger is marked balanced.
            </span>
            <span className="formula-code">
              closing_balance = opening_for_period + period_income - period_expense (exact NUMERIC(18,4) in{" "}
              {tenant.currency})
            </span>
          </div>
        </details>

        {loading ? (
          <div className="empty-state" role="status">
            Loading financial accounts and ledger reconciliation...
          </div>
        ) : summary && summary.reconciliation.accounts.length > 0 ? (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Account</th>
                  <th>Type</th>
                  <th className="num">Opening</th>
                  <th className="num">Period Income</th>
                  <th className="num">Period Expense</th>
                  <th className="num">Closing Balance</th>
                  {canWrite ? <th>Action</th> : null}
                </tr>
              </thead>
              <tbody>
                {summary.reconciliation.accounts.map((a) => {
                  const fullAcc = accounts.find((item) => item.id === a.account_id);
                  const isArchived = fullAcc?.status === "archived";
                  return (
                    <tr key={a.account_id}>
                      <td>
                        <div>{a.account_name}</div>
                        {isArchived ? <span className="status-pill status-idle">ARCHIVED</span> : null}
                      </td>
                      <td>
                        <span className="status-pill status-idle">{a.account_type}</span>
                      </td>
                      <td className="num">{a.opening_for_period}</td>
                      <td className="num">{a.period_income}</td>
                      <td className="num">{a.period_expense}</td>
                      <td className="num">{a.closing_balance}</td>
                      {canWrite ? (
                        <td>
                          <div className="action-row">
                            <button
                              type="button"
                              className="btn-secondary"
                              onClick={() =>
                                setEditingAccount({
                                  id: a.account_id,
                                  name: a.account_name,
                                  account_type: a.account_type,
                                })
                              }
                            >
                              Edit
                            </button>
                            {fullAcc ? (
                              <button
                                type="button"
                                className="btn-secondary"
                                onClick={() => void handleToggleAccountStatus(fullAcc)}
                              >
                                {isArchived ? "Restore" : "Archive"}
                              </button>
                            ) : null}
                          </div>
                        </td>
                      ) : null}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="empty-state">
            No financial accounts configured yet. Add an account and category below to start recording cash flow.
          </div>
        )}

        {editingAccount ? (
          <form className="form-stack" onSubmit={handleSaveEditAccount} noValidate>
            <div className="card-header">
              <h4>Edit Financial Account</h4>
              <button type="button" className="btn-secondary" onClick={() => setEditingAccount(null)}>
                Cancel
              </button>
            </div>
            <div className="form-row">
              <div className="field">
                <label htmlFor="edit-acc-name">Account Name</label>
                <input
                  id="edit-acc-name"
                  type="text"
                  value={editingAccount.name}
                  onChange={(e) => setEditingAccount({ ...editingAccount, name: e.target.value })}
                  required
                />
              </div>
              <div className="field">
                <label htmlFor="edit-acc-type">Account Type</label>
                <select
                  id="edit-acc-type"
                  value={editingAccount.account_type}
                  onChange={(e) => setEditingAccount({ ...editingAccount, account_type: e.target.value })}
                >
                  <option value="cash">Cash</option>
                  <option value="bank">Bank</option>
                  <option value="ewallet">E-Wallet</option>
                  <option value="other">Other</option>
                </select>
              </div>
            </div>
            <div className="action-row">
              <button type="submit" className="btn-primary" disabled={savingEditAccount}>
                {savingEditAccount ? "Saving..." : "Save Account Changes"}
              </button>
              <button type="button" className="btn-secondary" onClick={() => setEditingAccount(null)}>
                Cancel
              </button>
            </div>
          </form>
        ) : null}
      </article>

      <div className="split-layout">
        <article className="card card-dense cascade-reveal reveal-4">
          <div className="card-header">
            <h3>Financial Transactions</h3>
            <div className="action-row">
              <span className="status-pill status-active">ACTUAL: {filteredTransactions.length} entries</span>
              {transactions.length > 0 ? (
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() =>
                    downloadCsvFile(
                      `cuanih-transactions-${startDate}-to-${endDate}.csv`,
                      ["Date (UTC)", "Direction", "Description", `Amount (${tenant.currency})`, "Source"],
                      filteredTransactions.map((t) => [
                        t.occurred_at.slice(0, 10),
                        t.direction,
                        t.description || "Manual entry",
                        t.amount,
                        t.source_type,
                      ]),
                    )
                  }
                >
                  Export CSV
                </button>
              ) : null}
            </div>
          </div>

          {transactions.length > 0 ? (
            <div className="form-row">
              <div className="field">
                <label htmlFor="tx-search">Search Transactions</label>
                <input
                  id="tx-search"
                  type="search"
                  value={txSearch}
                  onChange={(e) => {
                    setTxSearch(e.target.value);
                    setTxPage(1);
                  }}
                  placeholder="Filter by description, date, or amount..."
                />
              </div>
              <div className="field">
                <label htmlFor="tx-dir-filter">Direction</label>
                <select
                  id="tx-dir-filter"
                  value={txDirFilter}
                  onChange={(e) => {
                    setTxDirFilter(e.target.value as "all" | "income" | "expense");
                    setTxPage(1);
                  }}
                >
                  <option value="all">All directions</option>
                  <option value="income">Income (+)</option>
                  <option value="expense">Expense (-)</option>
                </select>
              </div>
            </div>
          ) : null}

          {filteredTransactions.length === 0 ? (
            <div className="empty-state">
              {transactions.length === 0
                ? "No financial transactions recorded yet."
                : "No transactions match your search filter."}
            </div>
          ) : (
            <>
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Date (UTC)</th>
                      <th>Direction</th>
                      <th>Description</th>
                      <th className="num">Amount ({tenant.currency})</th>
                      {canWrite ? <th>Action</th> : null}
                    </tr>
                  </thead>
                  <tbody>
                    {pagedTransactions.map((t) => {
                      const isReversal = (t.description || "").startsWith("Reversal:");
                      return (
                        <tr key={t.id}>
                          <td className="mono">{t.occurred_at.slice(0, 10)}</td>
                          <td>
                            <span
                              className={
                                t.direction === "income" ? "status-pill status-active" : "status-pill status-danger"
                              }
                            >
                              {t.direction === "income" ? "+ INCOME" : "- EXPENSE"}
                            </span>
                          </td>
                          <td>{t.description || "Manual entry"}</td>
                          <td className="num">{t.amount}</td>
                          {canWrite ? (
                            <td>
                              {isReversal ? (
                                <span className="kpi-meta">Reversal entry</span>
                              ) : (
                                <button
                                  type="button"
                                  className="btn-secondary"
                                  disabled={reversingId === t.id}
                                  onClick={() => void handleReverseTx(t)}
                                >
                                  {reversingId === t.id ? "Reversing..." : "Reverse"}
                                </button>
                              )}
                            </td>
                          ) : null}
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              {totalTxPages > 1 ? (
                <div className="card-header">
                  <span className="kpi-meta">
                    Page {safeTxPage} of {totalTxPages}
                  </span>
                  <div className="action-row">
                    <button
                      type="button"
                      className="btn-secondary"
                      disabled={safeTxPage <= 1}
                      onClick={() => setTxPage((pg) => Math.max(1, pg - 1))}
                    >
                      Previous
                    </button>
                    <button
                      type="button"
                      className="btn-secondary"
                      disabled={safeTxPage >= totalTxPages}
                      onClick={() => setTxPage((pg) => Math.min(totalTxPages, pg + 1))}
                    >
                      Next
                    </button>
                  </div>
                </div>
              ) : null}
            </>
          )}
        </article>

        <div className="status-column">
          <article className="card card-dense cascade-reveal reveal-5">
            <div className="card-header">
              <h3>Record Income / Expense</h3>
              <span className={canWrite ? "status-pill status-active" : "status-pill status-idle"}>
                {canWrite ? "WRITE ENABLED" : "READ-ONLY"}
              </span>
            </div>
            {!canWrite ? (
              <div className="empty-state">
                Your current role (<span className="mono">{tenant.role}</span>) has view-only access to financial
                records.
              </div>
            ) : accounts.length === 0 || categories.length === 0 ? (
              <div className="empty-state">Create at least one account and one category below first.</div>
            ) : (
              <form className="form-stack" onSubmit={handleAddTransaction} noValidate>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="tx-dir">Direction</label>
                    <select
                      id="tx-dir"
                      value={txDirection}
                      onChange={(e) => {
                        const dir = e.target.value as "income" | "expense";
                        setTxDirection(dir);
                        const first = categories.find((c) => c.category_type === dir);
                        setTxCategoryId(first ? first.id : "");
                      }}
                    >
                      <option value="income">Income (+)</option>
                      <option value="expense">Expense (-)</option>
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="tx-amount">Amount ({tenant.currency})</label>
                    <input
                      id="tx-amount"
                      type="text"
                      inputMode="decimal"
                      className="mono"
                      value={txAmount}
                      onChange={(e) => setTxAmount(e.target.value)}
                      placeholder="150000.00"
                      required
                    />
                  </div>
                </div>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="tx-account">Account</label>
                    <select id="tx-account" value={txAccountId} onChange={(e) => setTxAccountId(e.target.value)}>
                      {accounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.name} ({a.account_type})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="tx-cat">Category</label>
                    <select id="tx-cat" value={txCategoryId} onChange={(e) => setTxCategoryId(e.target.value)}>
                      {matchingCategories.length === 0 ? (
                        <option value="">No {txDirection} category</option>
                      ) : (
                        matchingCategories.map((c) => (
                          <option key={c.id} value={c.id}>
                            {c.name}
                          </option>
                        ))
                      )}
                    </select>
                  </div>
                </div>
                <div className="field">
                  <label htmlFor="tx-desc">Description</label>
                  <input
                    id="tx-desc"
                    type="text"
                    value={txDesc}
                    onChange={(e) => setTxDesc(e.target.value)}
                    placeholder="Daily counter sales deposit"
                  />
                </div>
                <button type="submit" className="btn-primary" disabled={matchingCategories.length === 0}>
                  Record Transaction
                </button>
              </form>
            )}
          </article>

          {canWrite ? (
            <article className="card card-dense cascade-reveal reveal-6">
              <h3>Setup Accounts &amp; Categories</h3>
              <form className="form-stack" onSubmit={handleAddAccount} noValidate>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="acc-name">Account Name</label>
                    <input
                      id="acc-name"
                      type="text"
                      value={accName}
                      onChange={(e) => setAccName(e.target.value)}
                      placeholder="Kas Toko Utama"
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="acc-type">Type</label>
                    <select id="acc-type" value={accType} onChange={(e) => setAccType(e.target.value)}>
                      <option value="cash">Cash</option>
                      <option value="bank">Bank</option>
                      <option value="ewallet">E-Wallet</option>
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="acc-open">Opening Balance</label>
                    <input
                      id="acc-open"
                      type="text"
                      inputMode="decimal"
                      className="mono"
                      value={accOpening}
                      onChange={(e) => setAccOpening(e.target.value)}
                    />
                  </div>
                </div>
                <button type="submit" className="btn-secondary">
                  Add Account
                </button>
              </form>

              <form className="form-stack" onSubmit={handleAddCategory} noValidate>
                <div className="form-row">
                  <div className="field">
                    <label htmlFor="cat-name">Category Name</label>
                    <input
                      id="cat-name"
                      type="text"
                      value={catName}
                      onChange={(e) => setCatName(e.target.value)}
                      placeholder="Penjualan Harian"
                    />
                  </div>
                  <div className="field">
                    <label htmlFor="cat-type">Type</label>
                    <select
                      id="cat-type"
                      value={catType}
                      onChange={(e) => setCatType(e.target.value as "income" | "expense")}
                    >
                      <option value="income">Income</option>
                      <option value="expense">Expense</option>
                    </select>
                  </div>
                </div>
                <button type="submit" className="btn-secondary">
                  Add Category
                </button>
              </form>
            </article>
          ) : null}
        </div>
      </div>
    </section>
  );
}
