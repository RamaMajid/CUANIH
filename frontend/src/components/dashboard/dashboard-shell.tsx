"use client";

import Image from "next/image";
import Link from "next/link";
import { FormEvent, KeyboardEvent, useCallback, useEffect, useRef, useState } from "react";

import { PasswordField } from "@/components/ui/password-field";
import { ScrambleText } from "@/components/ui/scramble-text";
import {
  fetchCoreMe,
  fetchCoreTenantContext,
  MeResponse,
  TenantContextResponse,
} from "@/lib/api-client";
import { authClient } from "@/lib/auth-client";
import { applyTheme, readStoredTheme, ThemeMode } from "@/lib/theme";

import { AnalystSection } from "./analyst-section";
import { CommerceSection } from "./commerce-section";
import { FinanceSection } from "./finance-section";
import { ImportsSection } from "./imports-section";
import { MLInsightsSection } from "./ml-insights-section";
import { OverviewSection } from "./overview-section";
import { ScenariosSection } from "./scenarios-section";
import { BackupRecoveryPanel, CreateBusinessForm, TeamAccessPanel } from "./workspace-modals";

const TENANT_STORAGE_KEY = "cuanih-active-tenant";

type AuthMode = "signin" | "signup" | "forgot";
export type SectionId = "overview" | "commerce" | "finance" | "imports" | "ml" | "scenarios" | "analyst";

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

function deriveInitials(name?: string | null, email?: string | null): string {
  const source = (name ?? "").trim();
  if (source.length > 0) {
    const parts = source.split(/\s+/).filter(Boolean);
    if (parts.length >= 2) {
      return `${parts[0][0]}${parts[1][0]}`.toUpperCase();
    }
    return source.slice(0, 2).toUpperCase();
  }
  const mail = (email ?? "CU").trim();
  return mail.slice(0, 2).toUpperCase();
}

export function DashboardShell() {
  const { data: session, isPending: sessionLoading } = authClient.useSession();

  const [theme, setTheme] = useState<ThemeMode>("light");
  const [authMode, setAuthMode] = useState<AuthMode>("signin");
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [authSubmitting, setAuthSubmitting] = useState(false);
  const [authFeedback, setAuthFeedback] = useState<{ kind: "error" | "success"; text: string } | null>(null);

  const [activeTab, setActiveTab] = useState<SectionId>("overview");
  const [me, setMe] = useState<MeResponse | null>(null);
  const [selectedTenantId, setSelectedTenantId] = useState("");
  const [tenantContext, setTenantContext] = useState<TenantContextResponse | null>(null);
  const [workspaceLoading, setWorkspaceLoading] = useState(false);
  const [workspaceError, setWorkspaceError] = useState<string | null>(null);

  const [menuOpen, setMenuOpen] = useState(false);
  const [activeOverlay, setActiveOverlay] = useState<"none" | "create-business" | "team" | "backup">("none");
  const menuContainerRef = useRef<HTMLDivElement | null>(null);

  const initialDates = defaultDateRange();
  const [startDate, setStartDate] = useState(initialDates.start);
  const [endDate, setEndDate] = useState(initialDates.end);

  useEffect(() => {
    const initial = readStoredTheme();
    applyTheme(initial);
    const id = window.requestAnimationFrame(() => setTheme(initial));
    return () => window.cancelAnimationFrame(id);
  }, []);

  useEffect(() => {
    if (!menuOpen) {
      return;
    }
    function handleOutsideClick(event: MouseEvent) {
      if (menuContainerRef.current && !menuContainerRef.current.contains(event.target as Node)) {
        setMenuOpen(false);
      }
    }
    function handleEscape(event: globalThis.KeyboardEvent) {
      if (event.key === "Escape") {
        setMenuOpen(false);
        document.getElementById("account-menu-trigger")?.focus();
      }
    }
    document.addEventListener("mousedown", handleOutsideClick);
    document.addEventListener("keydown", handleEscape);
    return () => {
      document.removeEventListener("mousedown", handleOutsideClick);
      document.removeEventListener("keydown", handleEscape);
    };
  }, [menuOpen]);

  function handleToggleTheme() {
    const next: ThemeMode = theme === "light" ? "dark" : "light";
    setTheme(next);
    applyTheme(next);
  }

  function switchAuthMode(next: AuthMode) {
    if (next === authMode) {
      return;
    }
    setAuthMode(next);
    setName("");
    setEmail("");
    setPassword("");
    setShowPassword(false);
    setAuthFeedback(null);
  }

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
      let savedId = "";
      try {
        savedId = window.localStorage.getItem(TENANT_STORAGE_KEY) ?? "";
      } catch {
        // Ignore storage errors in restricted contexts.
      }
      const matched = activeMemberships.find((m) => m.tenant_id === savedId);
      const nextTenant = matched ? matched.tenant_id : activeMemberships[0].tenant_id;
      setSelectedTenantId(nextTenant);
      await loadTenantWorkspace(nextTenant);
    } else {
      setSelectedTenantId("");
      setTenantContext(null);
      setWorkspaceLoading(false);
    }
  }, [loadTenantWorkspace]);

  useEffect(() => {
    let cancelled = false;
    void Promise.resolve().then(() => {
      if (cancelled) return;
      if (session) {
        void loadIdentity();
      } else {
        setMe(null);
        setTenantContext(null);
        setSelectedTenantId("");
        setMenuOpen(false);
      }
    });
    return () => {
      cancelled = true;
    };
  }, [session, loadIdentity]);

  function handleAuthTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
      event.preventDefault();
      const next: AuthMode = authMode === "signin" ? "signup" : "signin";
      switchAuthMode(next);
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
    if (authMode === "forgot") {
      if (!trimmedEmail) {
        setAuthFeedback({ kind: "error", text: "Enter your work email address to request a password reset." });
        return;
      }
      setAuthSubmitting(true);
      try {
        const redirectTo =
          typeof window !== "undefined" ? `${window.location.origin}/reset-password` : "/reset-password";
        const res = await authClient.requestPasswordReset({
          email: trimmedEmail,
          redirectTo,
        });
        if (res.error) {
          setAuthFeedback({ kind: "error", text: res.error.message ?? "Unable to request password reset." });
          return;
        }
        setAuthFeedback({
          kind: "success",
          text: "If an account exists for that email, a password reset link has been sent (check your inbox or local server log).",
        });
      } catch {
        setAuthFeedback({ kind: "error", text: "Unable to reach local authentication service." });
      } finally {
        setAuthSubmitting(false);
      }
      return;
    }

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
      setShowPassword(false);
    } catch {
      setAuthFeedback({ kind: "error", text: "Unable to reach local authentication service." });
    } finally {
      setAuthSubmitting(false);
    }
  }

  async function handleSignOut() {
    setMenuOpen(false);
    await authClient.signOut();
    setMe(null);
    setTenantContext(null);
    setSelectedTenantId("");
    setEmail("");
    setPassword("");
    setName("");
    setShowPassword(false);
    setAuthFeedback({ kind: "success", text: "Signed out cleanly." });
  }

  const logoSrc = theme === "light" ? "/brand/cuanih-logo-light.svg" : "/brand/cuanih-logo-dark.svg";

  // Minimal, distraction-free centered glass auth screen when signed out
  if (!session && !sessionLoading) {
    const authHeadingText =
      authMode === "signin"
        ? "Sign in to your workspace"
        : authMode === "signup"
          ? "Create your local account"
          : "Reset your account password";

    return (
      <div className="auth-shell">
        <a href="#main-content" className="skip-link">
          Skip to main content
        </a>

        <header className="auth-topbar">
          <button
            type="button"
            className="btn-secondary"
            onClick={handleToggleTheme}
            aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"}
          >
            {theme === "light" ? "Dark Mode" : "Light Mode"}
          </button>
        </header>

        <main id="main-content" className="auth-stage">
          <article className="auth-card cascade-reveal reveal-0" aria-labelledby="auth-heading">
            <div className="auth-brand">
              <Image src={logoSrc} alt="CUANIH logo" width={168} height={46} priority />
              <p className="auth-tagline">Business clarity, made human.</p>
              <h1 id="auth-heading" className="auth-title">
                <ScrambleText text={authHeadingText} durationMs={420} />
              </h1>
            </div>

            <div
              className="tablist tablist-full"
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
                onClick={() => switchAuthMode("signin")}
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
                onClick={() => switchAuthMode("signup")}
              >
                Create Account
              </button>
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

              {authMode !== "forgot" ? (
                <PasswordField
                  id="dash-password"
                  label="Password"
                  value={password}
                  onChange={setPassword}
                  visible={showPassword}
                  onToggleVisible={() => setShowPassword((prev) => !prev)}
                  autoComplete={authMode === "signup" ? "new-password" : "current-password"}
                />
              ) : null}

              <button type="submit" className="btn-primary" disabled={authSubmitting}>
                {authSubmitting
                  ? authMode === "signup"
                    ? "Creating Account..."
                    : authMode === "forgot"
                      ? "Sending Reset Link..."
                      : "Signing In..."
                  : authMode === "signup"
                    ? "Create Account"
                    : authMode === "forgot"
                      ? "Send Password Reset Link"
                      : "Sign In"}
              </button>

              {authMode === "signin" ? (
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => switchAuthMode("forgot")}
                >
                  Forgot password?
                </button>
              ) : authMode === "forgot" ? (
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={() => switchAuthMode("signin")}
                >
                  Back to Sign In
                </button>
              ) : null}
            </form>

            <div className="auth-footer-link">
              <span>Local-first CUANIH</span>
              <Link href="/auth-check">Auth Diagnostics</Link>
            </div>
          </article>
        </main>
      </div>
    );
  }

  const userInitials = deriveInitials(session?.user.name, session?.user.email);

  return (
    <div className="shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      {/* Sculpted 3-Zone Header: Logo Left | Center Navigation Dock | Profile & Settings Dropdown Right */}
      <header className="topbar-sculpted">
        <div className="topbar-brand-zone">
          <Image src={logoSrc} alt="CUANIH logo" width={144} height={38} priority />
        </div>

        <nav aria-label="Operational dashboard sections" className="topbar-nav-dock">
          <div className="nav-dock-list" role="tablist" aria-label="Dashboard modules" onKeyDown={handleNavKeyDown}>
            {NAV_TABS.map((tab) => (
              <button
                key={tab.id}
                id={`nav-tab-${tab.id}`}
                type="button"
                role="tab"
                tabIndex={activeTab === tab.id ? 0 : -1}
                aria-selected={activeTab === tab.id}
                aria-controls={`panel-${tab.id}`}
                className={activeTab === tab.id ? "nav-dock-tab active" : "nav-dock-tab"}
                onClick={() => setActiveTab(tab.id)}
              >
                {tab.label}
              </button>
            ))}
          </div>
        </nav>

        <div className="topbar-profile-zone" ref={menuContainerRef}>
          <button
            id="account-menu-trigger"
            type="button"
            className="profile-trigger-btn"
            aria-label="Open workspace settings and profile menu"
            aria-expanded={menuOpen}
            aria-haspopup="true"
            aria-controls="account-menu-popover"
            onClick={() => setMenuOpen((prev) => !prev)}
          >
            <span className="profile-avatar-circle" aria-hidden="true">
              {userInitials}
            </span>
            <span className="profile-trigger-icon" aria-hidden="true">
              <svg
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                strokeLinejoin="round"
              >
                <circle cx="12" cy="12" r="3" />
                <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
              </svg>
            </span>
          </button>

          {menuOpen ? (
            <div
              id="account-menu-popover"
              className="account-popover"
              role="region"
              aria-label="Workspace settings and account profile"
            >
              <div className="account-popover-header">
                <div className="account-popover-identity">
                  <span className="profile-avatar-circle" aria-hidden="true">
                    {userInitials}
                  </span>
                  <div className="account-popover-text">
                    <span className="account-popover-name">
                      {session?.user.name || "CUANIH Operator"}
                    </span>
                    <span className="account-popover-email mono">{session?.user.email}</span>
                  </div>
                </div>
                {tenantContext ? (
                  <span className="status-pill status-active">{tenantContext.role.toUpperCase()}</span>
                ) : null}
              </div>

              {session && me && me.memberships.length > 0 ? (
                <div className="account-popover-section">
                  <label htmlFor="tenant-switcher" className="popover-section-label">
                    Active Business
                  </label>
                  <select
                    id="tenant-switcher"
                    className="tenant-select"
                    value={selectedTenantId}
                    onChange={(e) => {
                      const nextId = e.target.value;
                      setSelectedTenantId(nextId);
                      try {
                        window.localStorage.setItem(TENANT_STORAGE_KEY, nextId);
                      } catch {
                        // Ignore storage errors.
                      }
                      setActiveOverlay("none");
                      void loadTenantWorkspace(nextId);
                    }}
                  >
                    {me.memberships.map((m) => (
                      <option key={m.tenant_id} value={m.tenant_id}>
                        {m.tenant_name} ({m.role})
                      </option>
                    ))}
                  </select>
                </div>
              ) : null}

              <div className="account-popover-menu">
                <button
                  type="button"
                  className="popover-menu-item"
                  onClick={handleToggleTheme}
                  aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"}
                >
                  <span className="popover-menu-item-left">
                    <svg
                      width="17"
                      height="17"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      {theme === "light" ? (
                        <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
                      ) : (
                        <>
                          <circle cx="12" cy="12" r="5" />
                          <line x1="12" y1="1" x2="12" y2="3" />
                          <line x1="12" y1="21" x2="12" y2="23" />
                          <line x1="4.22" y1="4.22" x2="5.64" y2="5.64" />
                          <line x1="18.36" y1="18.36" x2="19.78" y2="19.78" />
                          <line x1="1" y1="12" x2="3" y2="12" />
                          <line x1="21" y1="12" x2="23" y2="12" />
                          <line x1="4.22" y1="19.78" x2="5.64" y2="18.36" />
                          <line x1="18.36" y1="5.64" x2="19.78" y2="4.22" />
                        </>
                      )}
                    </svg>
                    <span>Appearance</span>
                  </span>
                  <span className="popover-menu-item-meta">
                    {theme === "light" ? "Dark Mode" : "Light Mode"}
                  </span>
                </button>

                <button
                  type="button"
                  className="popover-menu-item"
                  onClick={() => {
                    setMenuOpen(false);
                    setActiveOverlay("create-business");
                  }}
                >
                  <span className="popover-menu-item-left">
                    <svg
                      width="17"
                      height="17"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <line x1="12" y1="5" x2="12" y2="19" />
                      <line x1="5" y1="12" x2="19" y2="12" />
                    </svg>
                    <span>New Business</span>
                  </span>
                  <span className="popover-menu-item-meta">Workspace</span>
                </button>

                {tenantContext?.permissions.includes("tenant:manage") ? (
                  <>
                    <button
                      type="button"
                      className="popover-menu-item"
                      onClick={() => {
                        setMenuOpen(false);
                        setActiveOverlay("team");
                      }}
                    >
                      <span className="popover-menu-item-left">
                        <svg
                          width="17"
                          height="17"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="2"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          aria-hidden="true"
                        >
                          <path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2" />
                          <circle cx="9" cy="7" r="4" />
                          <path d="M23 21v-2a4 4 0 0 0-3-3.87" />
                          <path d="M16 3.13a4 4 0 0 1 0 7.75" />
                        </svg>
                        <span>Team &amp; Role Access</span>
                      </span>
                      <span className="popover-menu-item-meta">Owner</span>
                    </button>

                    <button
                      type="button"
                      className="popover-menu-item"
                      onClick={() => {
                        setMenuOpen(false);
                        setActiveOverlay("backup");
                      }}
                    >
                      <span className="popover-menu-item-left">
                        <svg
                          width="17"
                          height="17"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="2"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          aria-hidden="true"
                        >
                          <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
                          <polyline points="7 10 12 15 17 10" />
                          <line x1="12" y1="15" x2="12" y2="3" />
                        </svg>
                        <span>Backup &amp; Recovery</span>
                      </span>
                      <span className="popover-menu-item-meta">Owner</span>
                    </button>
                  </>
                ) : null}

                <Link
                  href="/auth-check"
                  className="popover-menu-item"
                  onClick={() => setMenuOpen(false)}
                >
                  <span className="popover-menu-item-left">
                    <svg
                      width="17"
                      height="17"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                    </svg>
                    <span>Session &amp; Auth Check</span>
                  </span>
                  <span className="popover-menu-item-meta" aria-hidden="true">
                    &rarr;
                  </span>
                </Link>

                {session ? (
                  <>
                    <div className="popover-menu-divider" role="separator" />
                    <button
                      type="button"
                      className="popover-menu-item popover-menu-item-danger"
                      onClick={() => void handleSignOut()}
                    >
                      <span className="popover-menu-item-left">
                        <svg
                          width="17"
                          height="17"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="2"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          aria-hidden="true"
                        >
                          <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                          <polyline points="16 17 21 12 16 7" />
                          <line x1="21" y1="12" x2="9" y2="12" />
                        </svg>
                        <span>Sign Out</span>
                      </span>
                    </button>
                  </>
                ) : null}
              </div>
            </div>
          ) : null}
        </div>
      </header>

      <main id="main-content" className="main-grid">
        {sessionLoading ? (
          <div className="empty-state" role="status">
            Checking local session...
          </div>
        ) : (
          <>
            <section className="intro-block cascade-reveal reveal-0">
              <h1 className="page-title">
                {tenantContext ? `${tenantContext.tenant_name} Operations Hub` : "CUANIH Operations Hub"}
              </h1>
              <p className="lead">
                Business clarity, made human. Track sales, cash flow, imports, forecasts, and local AI insights in
                one workspace.
              </p>
            </section>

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
              <CreateBusinessForm
                title="Create Your First Business Workspace"
                subtitle={`Signed in as ${session?.user.email ?? "operator"}. Set up your first UMKM business to start tracking sales, cash flow, imports, and forecasts.`}
                onCreated={async (newTenantId) => {
                  try {
                    window.localStorage.setItem(TENANT_STORAGE_KEY, newTenantId);
                  } catch {
                    // Ignore storage errors.
                  }
                  await loadIdentity();
                }}
              />
            ) : (
              <>
                {activeOverlay === "create-business" ? (
                  <CreateBusinessForm
                    title="Create Additional Business Workspace"
                    subtitle="Launch a separate tenant-isolated workspace for another store or branch."
                    onCancel={() => setActiveOverlay("none")}
                    onCreated={async (newTenantId) => {
                      try {
                        window.localStorage.setItem(TENANT_STORAGE_KEY, newTenantId);
                      } catch {
                        // Ignore storage errors.
                      }
                      setActiveOverlay("none");
                      await loadIdentity();
                    }}
                  />
                ) : null}

                {activeOverlay === "team" && tenantContext.permissions.includes("tenant:manage") ? (
                  <TeamAccessPanel tenant={tenantContext} onClose={() => setActiveOverlay("none")} />
                ) : null}

                {activeOverlay === "backup" && tenantContext.permissions.includes("tenant:manage") ? (
                  <BackupRecoveryPanel
                    tenant={tenantContext}
                    onClose={() => setActiveOverlay("none")}
                    onRestored={async () => {
                      await loadTenantWorkspace(tenantContext.tenant_id);
                    }}
                  />
                ) : null}

                <div
                  key={activeTab}
                  id={`panel-${activeTab}`}
                  role="tabpanel"
                  aria-labelledby={`nav-tab-${activeTab}`}
                >
                  {activeTab === "overview" ? (
                    <OverviewSection
                      tenant={tenantContext}
                      startDate={startDate}
                      endDate={endDate}
                      onDateRangeChange={(s, e) => {
                        setStartDate(s);
                        setEndDate(e);
                      }}
                      onNavigate={(tab) => setActiveTab(tab)}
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
              </>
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
