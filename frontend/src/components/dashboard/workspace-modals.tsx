"use client";

import { ChangeEvent, FormEvent, useCallback, useEffect, useState } from "react";

import {
  addTenantMember,
  BackupRestoreResult,
  createTenant,
  exportTenantBackup,
  listTenantMembers,
  restoreTenantBackup,
  TenantBackupSnapshot,
  TenantContextResponse,
  TenantMember,
  updateTenantMember,
} from "@/lib/api-client";

interface CreateBusinessFormProps {
  title: string;
  subtitle: string;
  onCreated: (tenantId: string) => Promise<void>;
  onCancel?: () => void;
}

export function CreateBusinessForm({ title, subtitle, onCreated, onCancel }: CreateBusinessFormProps) {
  const [name, setName] = useState("");
  const [currency, setCurrency] = useState("IDR");
  const [timezone, setTimezone] = useState("Asia/Jakarta");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    if (name.trim().length < 2) {
      setError("Enter a business name with at least 2 characters.");
      return;
    }
    setSaving(true);
    const res = await createTenant({
      name: name.trim(),
      currency_code: currency,
      timezone,
    });
    setSaving(false);
    if (!res.ok) {
      setError(`${res.error.code}: ${res.error.message}`);
      return;
    }
    setName("");
    await onCreated(res.data.tenant_id);
  }

  return (
    <article className="card card-dense cascade-reveal reveal-0">
      <div className="card-header">
        <div>
          <h2>{title}</h2>
          <p className="muted">{subtitle}</p>
        </div>
        {onCancel ? (
          <button type="button" className="btn-secondary" onClick={onCancel}>
            Close
          </button>
        ) : null}
      </div>

      {error ? (
        <p className="alert alert-danger" role="alert">
          {error}
        </p>
      ) : null}

      <form className="form-stack" onSubmit={handleSubmit} noValidate>
        <div className="field">
          <label htmlFor="new-biz-name">Business Name</label>
          <input
            id="new-biz-name"
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Warung Kopi Nusantara"
            required
          />
        </div>
        <div className="form-row">
          <div className="field">
            <label htmlFor="new-biz-currency">Currency</label>
            <select id="new-biz-currency" value={currency} onChange={(e) => setCurrency(e.target.value)}>
              <option value="IDR">IDR (Indonesian Rupiah)</option>
              <option value="USD">USD (US Dollar)</option>
              <option value="SGD">SGD (Singapore Dollar)</option>
              <option value="MYR">MYR (Malaysian Ringgit)</option>
            </select>
          </div>
          <div className="field">
            <label htmlFor="new-biz-tz">Business Timezone</label>
            <select id="new-biz-tz" value={timezone} onChange={(e) => setTimezone(e.target.value)}>
              <option value="Asia/Jakarta">Asia/Jakarta (WIB)</option>
              <option value="Asia/Makassar">Asia/Makassar (WITA)</option>
              <option value="Asia/Jayapura">Asia/Jayapura (WIT)</option>
              <option value="UTC">UTC</option>
            </select>
          </div>
        </div>
        <div className="action-row">
          <button type="submit" className="btn-primary" disabled={saving}>
            {saving ? "Creating Business..." : "Create Business Workspace"}
          </button>
          {onCancel ? (
            <button type="button" className="btn-secondary" onClick={onCancel}>
              Cancel
            </button>
          ) : null}
        </div>
      </form>
    </article>
  );
}

interface TeamAccessPanelProps {
  tenant: TenantContextResponse;
  onClose: () => void;
}

export function TeamAccessPanel({ tenant, onClose }: TeamAccessPanelProps) {
  const [members, setMembers] = useState<TenantMember[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<"staff" | "analyst" | "owner">("staff");
  const [submitting, setSubmitting] = useState(false);

  const loadMembers = useCallback(async () => {
    setLoading(true);
    setError(null);
    const res = await listTenantMembers(tenant.tenant_id);
    if (!res.ok) {
      setError(`${res.error.code}: ${res.error.message}`);
      setLoading(false);
      return;
    }
    setMembers(res.data.items);
    setLoading(false);
  }, [tenant.tenant_id]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (!cancelled) void loadMembers();
    });
    return () => {
      cancelled = true;
    };
  }, [loadMembers]);

  async function handleAddMember(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setFeedback(null);
    if (!inviteEmail.trim()) {
      setFeedback({ kind: "error", text: "Enter the team member's registered email address." });
      return;
    }
    setSubmitting(true);
    const res = await addTenantMember(tenant.tenant_id, {
      email: inviteEmail.trim(),
      role: inviteRole,
    });
    setSubmitting(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setInviteEmail("");
    setFeedback({ kind: "success", text: `Added ${res.data.email} as ${res.data.role}.` });
    await loadMembers();
  }

  async function handleUpdate(member: TenantMember, next: { role?: "owner" | "staff" | "analyst"; status?: "active" | "suspended" }) {
    setFeedback(null);
    const res = await updateTenantMember(tenant.tenant_id, member.user_id, next);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }
    setFeedback({ kind: "success", text: `Updated ${member.email} (${res.data.role}, ${res.data.status}).` });
    await loadMembers();
  }

  return (
    <article className="card card-dense cascade-reveal reveal-0" aria-labelledby="team-access-heading">
      <div className="card-header">
        <div>
          <h2 id="team-access-heading">Team &amp; Role Access ({tenant.tenant_name})</h2>
          <p className="muted">
            Add staff or analysts who already created a CUANIH account, adjust roles, or suspend access.
          </p>
        </div>
        <button type="button" className="btn-secondary" onClick={onClose}>
          Close
        </button>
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

      <form className="form-stack" onSubmit={handleAddMember} noValidate>
        <div className="form-row">
          <div className="field">
            <label htmlFor="team-email">Registered User Email</label>
            <input
              id="team-email"
              type="email"
              value={inviteEmail}
              onChange={(e) => setInviteEmail(e.target.value)}
              placeholder="staff@warungku.id"
              required
            />
          </div>
          <div className="field">
            <label htmlFor="team-role">Role</label>
            <select
              id="team-role"
              value={inviteRole}
              onChange={(e) => setInviteRole(e.target.value as "staff" | "analyst" | "owner")}
            >
              <option value="staff">Staff (Commerce &amp; Finance entry)</option>
              <option value="analyst">Analyst (Forecasts &amp; Scenarios)</option>
              <option value="owner">Owner (Full Management &amp; Approvals)</option>
            </select>
          </div>
        </div>
        <button type="submit" className="btn-primary" disabled={submitting}>
          {submitting ? "Adding Member..." : "Add Team Member"}
        </button>
      </form>

      {loading ? (
        <div className="empty-state" role="status">
          Loading business members...
        </div>
      ) : (
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>Member</th>
                <th>Role</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {members.map((m) => (
                <tr key={m.user_id}>
                  <td>
                    <div>{m.name || "CUANIH User"}</div>
                    <div className="kpi-meta mono">{m.email}</div>
                  </td>
                  <td>
                    <select
                      aria-label={`Role for ${m.email}`}
                      className="tenant-select"
                      value={m.role}
                      onChange={(e) =>
                        void handleUpdate(m, { role: e.target.value as "owner" | "staff" | "analyst" })
                      }
                    >
                      <option value="owner">owner</option>
                      <option value="staff">staff</option>
                      <option value="analyst">analyst</option>
                    </select>
                  </td>
                  <td>
                    <span className={m.status === "active" ? "status-pill status-active" : "status-pill status-warning"}>
                      {m.status.toUpperCase()}
                    </span>
                  </td>
                  <td>
                    <button
                      type="button"
                      className="btn-secondary"
                      onClick={() =>
                        void handleUpdate(m, { status: m.status === "active" ? "suspended" : "active" })
                      }
                    >
                      {m.status === "active" ? "Suspend" : "Restore"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  );
}

interface BackupRecoveryPanelProps {
  tenant: TenantContextResponse;
  onClose: () => void;
  onRestored?: () => Promise<void>;
}

const MAX_BACKUP_FILE_BYTES = 5 * 1024 * 1024;

export function BackupRecoveryPanel({ tenant, onClose, onRestored }: BackupRecoveryPanelProps) {
  const [exporting, setExporting] = useState(false);
  const [lastExport, setLastExport] = useState<TenantBackupSnapshot | null>(null);
  const [loadedFileName, setLoadedFileName] = useState("");
  const [loadedSnapshot, setLoadedSnapshot] = useState<TenantBackupSnapshot | null>(null);
  const [dryRunResult, setDryRunResult] = useState<BackupRestoreResult | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const [validating, setValidating] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [feedback, setFeedback] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  async function handleExport() {
    setFeedback(null);
    setExporting(true);
    const res = await exportTenantBackup(tenant.tenant_id);
    setExporting(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }

    setLastExport(res.data);
    const jsonText = JSON.stringify(res.data, null, 2);
    const blob = new Blob([jsonText], { type: "application/json;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const dateTag = res.data.exported_at_utc.slice(0, 10);
    const safeSlug = tenant.tenant_name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || "business";
    const link = document.createElement("a");
    link.href = url;
    link.download = `cuanih-backup-${safeSlug}-${dateTag}.json`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);

    setFeedback({
      kind: "success",
      text: `Downloaded verified JSON snapshot (SHA-256 ${res.data.checksum_sha256.slice(0, 16)}...).`,
    });
  }

  async function handleFileSelect(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;

    setFeedback(null);
    setDryRunResult(null);
    setLoadedSnapshot(null);
    setConfirmed(false);

    if (file.size > MAX_BACKUP_FILE_BYTES) {
      setFeedback({ kind: "error", text: "Backup file exceeds the 5 MB limit." });
      return;
    }

    let parsed: TenantBackupSnapshot;
    try {
      const text = await file.text();
      parsed = JSON.parse(text) as TenantBackupSnapshot;
    } catch {
      setFeedback({ kind: "error", text: "Selected file is not valid JSON." });
      return;
    }

    setLoadedFileName(file.name);
    setLoadedSnapshot(parsed);
    setValidating(true);
    const res = await restoreTenantBackup(tenant.tenant_id, parsed, true, false);
    setValidating(false);
    if (!res.ok) {
      setLoadedSnapshot(null);
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }

    setDryRunResult(res.data);
    setFeedback({
      kind: "success",
      text: "Checksum verified. Review the preview below and confirm to merge missing records.",
    });
  }

  async function handleConfirmRestore() {
    if (!loadedSnapshot || !confirmed) return;
    setFeedback(null);
    setRestoring(true);
    const res = await restoreTenantBackup(tenant.tenant_id, loadedSnapshot, false, true);
    setRestoring(false);
    if (!res.ok) {
      setFeedback({ kind: "error", text: `${res.error.code}: ${res.error.message}` });
      return;
    }

    setDryRunResult(res.data);
    setConfirmed(false);
    setLoadedSnapshot(null);
    const totalInserted =
      res.data.inserted.products +
      res.data.inserted.customers +
      res.data.inserted.suppliers +
      res.data.inserted.finance_accounts +
      res.data.inserted.finance_categories +
      res.data.inserted.finance_transactions;
    setFeedback({
      kind: "success",
      text: `Non-destructive restore completed (${totalInserted} missing records restored; existing records kept intact).`,
    });
    if (onRestored) {
      await onRestored();
    }
  }

  return (
    <article className="card card-dense cascade-reveal reveal-0" aria-labelledby="backup-recovery-heading">
      <div className="card-header">
        <div>
          <h2 id="backup-recovery-heading">Backup &amp; Recovery ({tenant.tenant_name})</h2>
          <p className="muted">
            Export an integrity-checked JSON snapshot of this business or run a non-destructive verified restore.
            Existing records are never overwritten.
          </p>
        </div>
        <button type="button" className="btn-secondary" onClick={onClose}>
          Close
        </button>
      </div>

      {feedback ? (
        <p className={feedback.kind === "error" ? "alert alert-danger" : "alert alert-success"} role="status">
          {feedback.text}
        </p>
      ) : null}

      <div className="workspace-columns">
        <div className="form-stack">
          <h3>1. Download Business Snapshot</h3>
          <p className="muted">
            Includes products, customers, suppliers, financial accounts, categories, and ledger transactions with a
            SHA-256 integrity seal.
          </p>
          <button type="button" className="btn-primary" disabled={exporting} onClick={() => void handleExport()}>
            {exporting ? "Exporting Snapshot..." : "Download Verified Backup (.json)"}
          </button>
          {lastExport ? (
            <div className="empty-state">
              <div>
                <strong>Checksum (SHA-256):</strong> <span className="mono">{lastExport.checksum_sha256.slice(0, 24)}...</span>
              </div>
              <div className="kpi-meta">
                Products: {lastExport.counts.products} | Customers: {lastExport.counts.customers} | Suppliers:{" "}
                {lastExport.counts.suppliers} | Accounts: {lastExport.counts.finance_accounts} | Transactions:{" "}
                {lastExport.counts.finance_transactions}
              </div>
            </div>
          ) : null}
        </div>

        <div className="form-stack">
          <h3>2. Validate &amp; Restore Snapshot</h3>
          <p className="muted">
            Select a previously exported CUANIH backup file. The server validates its SHA-256 checksum and runs a
            dry-run preview before any data is restored.
          </p>
          <div className="field">
            <label htmlFor="backup-restore-file">Backup Snapshot File (.json, max 5 MB)</label>
            <input
              id="backup-restore-file"
              type="file"
              accept=".json,application/json"
              disabled={validating || restoring}
              onChange={(e) => void handleFileSelect(e)}
            />
          </div>

          {validating ? (
            <div className="empty-state" role="status">
              Verifying SHA-256 checksum and running dry-run preview...
            </div>
          ) : null}

          {dryRunResult ? (
            <div className="form-stack">
              <div className="card-header">
                <span className="kpi-meta mono">{loadedFileName || "Verified snapshot"}</span>
                <span className="status-pill status-active">
                  {dryRunResult.dry_run ? "DRY-RUN VERIFIED" : "RESTORE APPLIED"}
                </span>
              </div>
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Entity</th>
                      <th className="num">In File</th>
                      <th className="num">{dryRunResult.dry_run ? "Will Restore" : "Restored"}</th>
                      <th className="num">Already Present</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr>
                      <td>Products &amp; Services</td>
                      <td className="num">{dryRunResult.snapshot_total.products}</td>
                      <td className="num">{dryRunResult.inserted.products}</td>
                      <td className="num">{dryRunResult.skipped.products}</td>
                    </tr>
                    <tr>
                      <td>Customers</td>
                      <td className="num">{dryRunResult.snapshot_total.customers}</td>
                      <td className="num">{dryRunResult.inserted.customers}</td>
                      <td className="num">{dryRunResult.skipped.customers}</td>
                    </tr>
                    <tr>
                      <td>Suppliers</td>
                      <td className="num">{dryRunResult.snapshot_total.suppliers}</td>
                      <td className="num">{dryRunResult.inserted.suppliers}</td>
                      <td className="num">{dryRunResult.skipped.suppliers}</td>
                    </tr>
                    <tr>
                      <td>Finance Accounts</td>
                      <td className="num">{dryRunResult.snapshot_total.finance_accounts}</td>
                      <td className="num">{dryRunResult.inserted.finance_accounts}</td>
                      <td className="num">{dryRunResult.skipped.finance_accounts}</td>
                    </tr>
                    <tr>
                      <td>Finance Categories</td>
                      <td className="num">{dryRunResult.snapshot_total.finance_categories}</td>
                      <td className="num">{dryRunResult.inserted.finance_categories}</td>
                      <td className="num">{dryRunResult.skipped.finance_categories}</td>
                    </tr>
                    <tr>
                      <td>Finance Transactions</td>
                      <td className="num">{dryRunResult.snapshot_total.finance_transactions}</td>
                      <td className="num">{dryRunResult.inserted.finance_transactions}</td>
                      <td className="num">{dryRunResult.skipped.finance_transactions}</td>
                    </tr>
                  </tbody>
                </table>
              </div>

              {dryRunResult.dry_run && loadedSnapshot ? (
                <>
                  <label className="action-row" htmlFor="confirm-restore-checkbox">
                    <input
                      id="confirm-restore-checkbox"
                      type="checkbox"
                      checked={confirmed}
                      onChange={(e) => setConfirmed(e.target.checked)}
                    />
                    <span>
                      I confirm merging missing records into <strong>{tenant.tenant_name}</strong> (existing records
                      stay untouched).
                    </span>
                  </label>
                  <button
                    type="button"
                    className="btn-primary"
                    disabled={!confirmed || restoring}
                    onClick={() => void handleConfirmRestore()}
                  >
                    {restoring ? "Restoring Records..." : "Confirm & Restore Missing Records"}
                  </button>
                </>
              ) : null}
            </div>
          ) : null}
        </div>
      </div>
    </article>
  );
}

