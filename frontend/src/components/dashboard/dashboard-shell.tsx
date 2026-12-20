"use client";

import Image from "next/image";
import Link from "next/link";
import { FormEvent, KeyboardEvent, useCallback, useEffect, useState } from "react";

import {
  fetchCoreMe,
  fetchCoreTenantContext,
  MeResponse,
  TenantContextResponse,
} from "@/lib/api-client";
import { authClient } from "@/lib/auth-client";

import { AnalystSection } from "./analyst-section";
import { CommerceSection } from "./commerce-section";
import { FinanceSection } from "./finance-section";
import { ImportsSection } from "./imports-section";
import { MLInsightsSection } from "./ml-insights-section";
import { OverviewSection } from "./overview-section";
import { ScenariosSection } from "./scenarios-section";

type ThemeMode = "light" | "dark";
type AuthMode = "signin" | "signup";
type SectionId = "overview" | "commerce" | "finance" | "imports" | "ml" | "scenarios" | "analyst";

const NAV_TABS: Array<{ id: SectionId; label: string }> = [
  { id: "overview", label: "Overview" },
  { id: "commerce", label: "Commerce" },
  { id: "finance", label: "Finance" },
  { id: "imports", label: "Imports" },
  { id: "ml", label: "ML Insights" },
  { id: "scenarios", label: "Scenarios" },
  { id: "analyst", label: "AI Analyst" },
];

function defaultDateRange(): { start: string; end: string } {
  const now = new Date();
  const year = now.getUTCFullYear();
  const month = String(now.getUTCMonth() + 1).padStart(2, "0");
  const day = String(now.getUTCDate()).padStart(2, "0");
  return { start: `${year}-${month}-01`, end: `${year}-${month}-${day}` };
}

export function DashboardShell() {
  const { data: session, isPending: sessionLoading } = authClient.useSession();

  const [theme, setTheme] = useState<ThemeMode>("light");
  const [authMode, setAuthMode] = useState<AuthMode>("signin");
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [authSubmitting, setAuthSubmitting] = useState(false);
  const [authFeedback, setAuthFeedback] = useState<{ kind: "error" | "success"; text: string } | null>(null);

  const [activeTab, setActiveTab] = useState<SectionId>("overview");
  const [me, setMe] = useState<MeResponse | null>(null);
  const [selectedTenantId, setSelectedTenantId] = useState("");
  const [tenantContext, setTenantContext] = useState<TenantContextResponse | null>(null);
  const [workspaceLoading, setWorkspaceLoading] = useState(false);
  const [workspaceError, setWorkspaceError] = useState<string | null>(null);

  const initialDates = defaultDateRange();
  const [startDate, setStartDate] = useState(initialDates.start);
  const [endDate, setEndDate] = useState(initialDates.end);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
  }, [theme]);

  const loadTenantWorkspace = useCallback(async (tenantId: string) => {
    if (!tenantId) {
      setTenantContext(null);
      return;
    }
    setWorkspaceLoading(true);
    setWorkspaceError(null);
    const ctxRes = await fetchCoreTenantContext(tenantId);
    if (!ctxRes.ok) {
      setTenantContext(null);
      setWorkspaceError(`${ctxRes.error.code}: ${ctxRes.error.message}`);
      setWorkspaceLoading(false);
      return;
    }
    setTenantContext(ctxRes.data);
    setWorkspaceLoading(false);
  }, []);

  const loadIdentity = useCallback(async () => {
    setWorkspaceLoading(true);
    setWorkspaceError(null);
    const meRes = await fetchCoreMe();
    if (!meRes.ok) {
      setMe(null);
      setTenantContext(null);
      setWorkspaceError(`${meRes.error.code}: ${meRes.error.message}`);
      setWorkspaceLoading(false);
      return;
    }
    setMe(meRes.data);
    const activeMemberships = meRes.data.memberships.filter((m) => m.status === "active");
    if (activeMemberships.length > 0) {
      const nextTenant = activeMemberships[0].tenant_id;
      setSelectedTenantId(nextTenant);
      await loadTenantWorkspace(nextTenant);
    } else {
      setSelectedTenantId("");
      setTenantContext(null);
      setWorkspaceLoading(false);
    }
  }, [loadTenantWorkspace]);

  useEffect(() => {
    if (session) {
      void loadIdentity();
    } else {
      setMe(null);
      setTenantContext(null);
      setSelectedTenantId("");
    }
  }, [session, loadIdentity]);

  function handleAuthTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
      event.preventDefault();
      const next: AuthMode = authMode === "signin" ? "signup" : "signin";
      setAuthMode(next);
      setAuthFeedback(null);
      document.getElementById(`auth-tab-${next}`)?.focus();
    }
  }

  function handleNavKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const idx = NAV_TABS.findIndex((t) => t.id === activeTab);
    let nextId: SectionId | null = null;
    if (event.key === "ArrowRight") {
      event.preventDefault();
      nextId = NAV_TABS[(idx + 1) % NAV_TABS.length].id;
    } else if (event.key === "ArrowLeft") {
      event.preventDefault();
      nextId = NAV_TABS[(idx - 1 + NAV_TABS.length) % NAV_TABS.length].id;
    } else if (event.key === "Home") {
      event.preventDefault();
      nextId = NAV_TABS[0].id;
    } else if (event.key === "End") {
      event.preventDefault();
      nextId = NAV_TABS[NAV_TABS.length - 1].id;
    }
    if (nextId) {
      setActiveTab(nextId);
      document.getElementById(`nav-tab-${nextId}`)?.focus();
    }
  }

  async function handleAuthSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setAuthFeedback(null);
    const trimmedEmail = email.trim();
    if (!trimmedEmail || !password) {
      setAuthFeedback({ kind: "error", text: "Email and password are required." });
      return;
    }
    if (authMode === "signup" && !name.trim()) {
      setAuthFeedback({ kind: "error", text: "Full name is required to create an account." });
      return;
    }

    setAuthSubmitting(true);
    try {
      if (authMode === "signup") {
        const res = await authClient.signUp.email({
          email: trimmedEmail,
          password,
          name: name.trim(),
        });
        if (res.error) {
          setAuthFeedback({ kind: "error", text: res.error.message ?? "Sign-up failed." });
          return;
        }
        setAuthFeedback({ kind: "success", text: "Account created and signed in." });
      } else {
        const res = await authClient.signIn.email({
          email: trimmedEmail,
          password,
        });
        if (res.error) {
          setAuthFeedback({ kind: "error", text: res.error.message ?? "Invalid email or password." });
          return;
        }
        setAuthFeedback({ kind: "success", text: "Signed in successfully." });
      }
      setPassword("");
    } catch {
      setAuthFeedback({ kind: "error", text: "Unable to reach local authentication service." });
    } finally {
      setAuthSubmitting(false);
    }
  }

  async function handleSignOut() {
    await authClient.signOut();
    setMe(null);
    setTenantContext(null);
    setSelectedTenantId("");
    setAuthFeedback({ kind: "success", text: "Signed out cleanly." });
  }

  const logoSrc = theme === "light" ? "/brand/cuanih-logo-light.svg" : "/brand/cuanih-logo-dark.svg";

  return (
    <div className="shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      <header className="topbar">
        <div className="brand-lockup">
          <Image src={logoSrc} alt="CUANIH logo" width={160} height={44} priority />
          <span className="stage-tag">Business clarity, made human.</span>
        </div>

        <div className="topbar-controls">
          {session && me && me.memberships.length > 0 ? (
            <>
              <label htmlFor="tenant-switcher" className="stage-tag">
                Business:
              </label>
              <select
                id="tenant-switcher"
                className="tenant-select"
                value={selectedTenantId}
                onChange={(e) => {
                  const nextId = e.target.value;
                  setSelectedTenantId(nextId);
                  void loadTenantWorkspace(nextId);
                }}
              >
                {me.memberships.map((m) => (
                  <option key={m.tenant_id} value={m.tenant_id}>
                    {m.tenant_name} ({m.role})
                  </option>
                ))}
              </select>
            </>
          ) : null}

          {tenantContext ? (
            <span className="status-pill status-active">ROLE: {tenantContext.role.toUpperCase()}</span>
          ) : null}

          <button
            type="button"
            className="btn-secondary"
            onClick={() => setTheme((prev) => (prev === "light" ? "dark" : "light"))}
            aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"}
          >
            {theme === "light" ? "Dark Mode" : "Light Mode"}
          </button>

          {session ? (
            <button type="button" className="btn-secondary" onClick={() => void handleSignOut()}>
              Sign Out
            </button>
          ) : null}
        </div>
      </header>

      <main id="main-content" className="main-grid">
        {sessionLoading ? (
          <div className="empty-state" role="status">
            Checking local session...
          </div>
        ) : !session ? (
          <>
            <section className="intro-block">
              <h1 className="page-title">Local-First UMKM Analytics &amp; Operations</h1>
              <p className="lead">
                Sign in to access tenant-isolated commerce workflows, deterministic decimal cash-flow ledgers,
                validated CSV imports, human-approved scenarios, and your guarded local AI analyst.
              </p>
            </section>

            <div className="workspace-columns">
              <article className="card">
                <div className="card-header">
                  <h2>Account Access</h2>
                  <div
                    className="tablist"
                    role="tablist"
                    aria-label="Authentication mode"
                    onKeyDown={handleAuthTabKeyDown}
                  >
                    <button
                      id="auth-tab-signin"
                      type="button"
                      role="tab"
                      tabIndex={authMode === "signin" ? 0 : -1}
                      aria-selected={authMode === "signin"}
                      aria-controls="auth-form-panel"
                      className={authMode === "signin" ? "tab active" : "tab"}
                      onClick={() => {
                        setAuthMode("signin");
                        setAuthFeedback(null);
                      }}
                    >
                      Sign In
                    </button>
                    <button
                      id="auth-tab-signup"
                      type="button"
                      role="tab"
                      tabIndex={authMode === "signup" ? 0 : -1}
                      aria-selected={authMode === "signup"}
                      aria-controls="auth-form-panel"
                      className={authMode === "signup" ? "tab active" : "tab"}
                      onClick={() => {
                        setAuthMode("signup");
                        setAuthFeedback(null);
                      }}
                    >
                      Create Account
                    </button>
                  </div>
                </div>

                {authFeedback ? (
                  <p
                    className={authFeedback.kind === "error" ? "alert alert-danger" : "alert alert-success"}
                    role={authFeedback.kind === "error" ? "alert" : "status"}
                  >
                    {authFeedback.text}
                  </p>
                ) : null}

                <form
                  id="auth-form-panel"
                  role="tabpanel"
                  aria-labelledby={authMode === "signin" ? "auth-tab-signin" : "auth-tab-signup"}
                  className="auth-form"
                  onSubmit={handleAuthSubmit}
                  noValidate
                >
                  {authMode === "signup" ? (
                    <div className="field">
                      <label htmlFor="dash-name">Full Name</label>
                      <input
                        id="dash-name"
                        type="text"
                        autoComplete="name"
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        placeholder="Siti Rahma"
                        required
                      />
                    </div>
                  ) : null}

                  <div className="field">
                    <label htmlFor="dash-email">Work Email</label>
                    <input
                      id="dash-email"
                      type="email"
                      autoComplete="email"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder="owner@warungku.id"
                      required
                    />
                  </div>

                  <div className="field">
                    <label htmlFor="dash-password">Password</label>
                    <input
                      id="dash-password"
                      type="password"
                      autoComplete={authMode === "signup" ? "new-password" : "current-password"}
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      placeholder="Minimum 8 characters"
                      required
                    />
                  </div>

                  <button type="submit" className="btn-primary" disabled={authSubmitting}>
                    {authSubmitting
                      ? authMode === "signup"
                        ? "Creating Account..."
                        : "Signing In..."
                      : authMode === "signup"
                        ? "Create Local Account"
                        : "Sign In to Workspace"}
                  </button>
                </form>
              </article>

              <article className="card">
                <div className="card-header">
                  <h2>Built for Trustworthy UMKM Operations</h2>
                  <span className="status-pill status-active">LOCAL-FIRST</span>
                </div>
                <dl className="kv-list">
                  <div>
                    <dt>Tenant Isolation</dt>
                    <dd>
                      Every request verifies Better Auth EdDSA JWTs locally and enforces PostgreSQL membership,
                      RBAC, and Row-Level Security.
                    </dd>
                  </div>
                  <div>
                    <dt>Deterministic Finance</dt>
                    <dd>
                      Money amounts use fixed-precision decimals (NUMERIC 18,4) with explicit timezone boundaries
                      and transparent metric definitions.
                    </dd>
                  </div>
                  <div>
                    <dt>Guarded Intelligence</dt>
                    <dd>
                      Actuals, estimates, forecasts, and demo data are visibly distinguished. Consequential actions
                      always require human approval.
                    </dd>
                  </div>
                </dl>
              </article>
            </div>
          </>
        ) : (
          <>
            <section className="intro-block">
              <h1 className="page-title">
                {tenantContext ? `${tenantContext.tenant_name} Operations Hub` : "CUANIH Operations Hub"}
              </h1>
              <p className="lead">
                Tenant-scoped commerce, deterministic decimal cash flow, validated imports, human-approved
                scenarios, and grounded local AI analysis.
              </p>
            </section>

            <nav aria-label="Operational dashboard sections">
              <div className="nav-bar" role="tablist" aria-label="Dashboard modules" onKeyDown={handleNavKeyDown}>
                {NAV_TABS.map((tab) => (
                  <button
                    key={tab.id}
                    id={`nav-tab-${tab.id}`}
                    type="button"
                    role="tab"
                    tabIndex={activeTab === tab.id ? 0 : -1}
                    aria-selected={activeTab === tab.id}
                    aria-controls={`panel-${tab.id}`}
                    className={activeTab === tab.id ? "nav-tab active" : "nav-tab"}
                    onClick={() => setActiveTab(tab.id)}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            </nav>

            {workspaceError ? (
              <p className="alert alert-danger" role="alert">
                {workspaceError}
              </p>
            ) : null}

            {workspaceLoading && !tenantContext ? (
              <div className="empty-state" role="status">
                Loading verified tenant permissions from Go Core API...
              </div>
            ) : !tenantContext ? (
              <article className="card">
                <h2>No Active Tenant Membership Found</h2>
                <p className="muted">
                  Signed in as <span className="mono">{session.user.email}</span>, but no active tenant membership
                  was returned by <span className="mono">GET /api/v1/me</span>. Assign a tenant membership in
                  PostgreSQL or inspect token diagnostics on the Auth Validation page.
                </p>
                <div className="action-row">
                  <button type="button" className="btn-primary" onClick={() => void loadIdentity()}>
                    Retry Membership Check
                  </button>
                  <Link href="/auth-check" className="btn-secondary btn-link">
                    Open Auth Diagnostics
                  </Link>
                </div>
              </article>
            ) : (
              <div id={`panel-${activeTab}`} role="tabpanel" aria-labelledby={`nav-tab-${activeTab}`}>
                {activeTab === "overview" ? (
                  <OverviewSection
                    tenant={tenantContext}
                    startDate={startDate}
                    endDate={endDate}
                    onDateRangeChange={(s, e) => {
                      setStartDate(s);
                      setEndDate(e);
                    }}
                  />
                ) : null}
                {activeTab === "commerce" ? <CommerceSection tenant={tenantContext} /> : null}
                {activeTab === "finance" ? (
                  <FinanceSection tenant={tenantContext} startDate={startDate} endDate={endDate} />
                ) : null}
                {activeTab === "imports" ? <ImportsSection tenant={tenantContext} /> : null}
                {activeTab === "ml" ? <MLInsightsSection tenant={tenantContext} /> : null}
                {activeTab === "scenarios" ? <ScenariosSection tenant={tenantContext} /> : null}
                {activeTab === "analyst" ? (
                  <AnalystSection tenant={tenantContext} startDate={startDate} endDate={endDate} />
                ) : null}
              </div>
            )}
          </>
        )}
      </main>

      <footer className="footer">
        <span>CUANIH | Commerce, Unified Analytics &amp; Intelligence Hub</span>
        <div className="action-row">
          <Link href="/auth-check">Auth &amp; JWKS Diagnostics</Link>
          <span>Local-first PostgreSQL &amp; Go Core API</span>
        </div>
      </footer>
    </div>
  );
}

