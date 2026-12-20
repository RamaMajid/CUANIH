"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";

import {
  addTenantMember,
  createTenant,
  listTenantMembers,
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

