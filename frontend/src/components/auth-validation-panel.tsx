"use client";

import Image from "next/image";
import Link from "next/link";
import { FormEvent, KeyboardEvent, useEffect, useState } from "react";

import { PasswordField } from "@/components/ui/password-field";
import { ScrambleText } from "@/components/ui/scramble-text";
import {
  ApiResult,
  fetchCoreMe,
  fetchCoreTenantContext,
  getApiBaseUrl,
  MeResponse,
  TenantContextResponse,
} from "@/lib/api-client";
import { authClient } from "@/lib/auth-client";
import { applyTheme, readStoredTheme, ThemeMode } from "@/lib/theme";

type AuthMode = "signin" | "signup";

interface TokenProbeState {
  status: "idle" | "loading" | "ready" | "error";
  message: string;
  details: {
    jwksKeyCount: number;
    kid: string;
    alg: string;
    iss: string;
    aud: string;
    exp: string;
  } | null;
}

function decodeJwtMetadata(rawToken: string): {
  kid: string;
  alg: string;
  iss: string;
  aud: string;
  exp: string;
} | null {
  const parts = rawToken.split(".");
  if (parts.length !== 3) {
    return null;
  }
  try {
    const decodePart = (segment: string) => {
      const normalized = segment.replace(/-/g, "+").replace(/_/g, "/");
      const padded = normalized.padEnd(normalized.length + ((4 - (normalized.length % 4)) % 4), "=");
      return JSON.parse(atob(padded)) as Record<string, unknown>;
    };
    const header = decodePart(parts[0]);
    const payload = decodePart(parts[1]);
    const expUnix = typeof payload.exp === "number" ? payload.exp : 0;
    const audVal = Array.isArray(payload.aud)
      ? payload.aud.join(", ")
      : String(payload.aud ?? "");

    return {
      kid: String(header.kid ?? ""),
      alg: String(header.alg ?? ""),
      iss: String(payload.iss ?? ""),
      aud: audVal,
      exp: expUnix > 0 ? new Date(expUnix * 1000).toISOString() : "",
    };
  } catch {
    return null;
  }
}

export function AuthValidationPanel() {
  const { data: session, isPending: sessionLoading, error: sessionError } = authClient.useSession();

  const [theme, setTheme] = useState<ThemeMode>("light");
  const [mode, setMode] = useState<AuthMode>("signin");
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [feedback, setFeedback] = useState<{ kind: "error" | "success"; text: string } | null>(null);

  const [tokenProbe, setTokenProbe] = useState<TokenProbeState>({
    status: "idle",
    message: "",
    details: null,
  });

  const [meLoading, setMeLoading] = useState(false);
  const [meResult, setMeResult] = useState<ApiResult<MeResponse> | null>(null);

  const [tenantIdInput, setTenantIdInput] = useState("");
  const [tenantLoading, setTenantLoading] = useState(false);
  const [tenantResult, setTenantResult] = useState<ApiResult<TenantContextResponse> | null>(null);

  useEffect(() => {
    const initial = readStoredTheme();
    applyTheme(initial);
    const id = window.requestAnimationFrame(() => setTheme(initial));
    return () => window.cancelAnimationFrame(id);
  }, []);

  const toggleTheme = () => {
    const next: ThemeMode = theme === "light" ? "dark" : "light";
    setTheme(next);
    applyTheme(next);
  };

  function switchAuthMode(next: AuthMode) {
    if (next === mode) {
      return;
    }
    setMode(next);
    setName("");
    setEmail("");
    setPassword("");
    setShowPassword(false);
    setFeedback(null);
  }

  function handleTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "ArrowRight" || event.key === "ArrowLeft") {
      event.preventDefault();
      const next: AuthMode = mode === "signin" ? "signup" : "signin";
      switchAuthMode(next);
      document.getElementById(`tab-${next}`)?.focus();
    }
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFeedback(null);

    const trimmedEmail = email.trim();
    if (!trimmedEmail || !password) {
      setFeedback({ kind: "error", text: "Email and password are required." });
      return;
    }
    if (mode === "signup" && !name.trim()) {
      setFeedback({ kind: "error", text: "Full name is required to create an account." });
      return;
    }
    if (password.length < 8) {
      setFeedback({ kind: "error", text: "Password must be at least 8 characters." });
      return;
    }

    setSubmitting(true);
    try {
      if (mode === "signup") {
        const result = await authClient.signUp.email({
          name: name.trim(),
          email: trimmedEmail,
          password,
        });
        if (result.error) {
          setFeedback({
            kind: "error",
            text: result.error.message ?? "Could not create account. Verify your input and database connection.",
          });
          return;
        }
        setPassword("");
        setFeedback({ kind: "success", text: "Account created and session started." });
      } else {
        const result = await authClient.signIn.email({
          email: trimmedEmail,
          password,
        });
        if (result.error) {
          setFeedback({
            kind: "error",
            text: result.error.message ?? "Invalid email or password.",
          });
          return;
        }
        setPassword("");
        setFeedback({ kind: "success", text: "Signed in successfully." });
      }
    } catch {
      setFeedback({
        kind: "error",
        text: "Auth request failed. Confirm PostgreSQL is running and Better Auth tables are migrated.",
      });
    } finally {
      setSubmitting(false);
    }
  }

  async function handleSignOut() {
    setFeedback(null);
    setSubmitting(true);
    try {
      await authClient.signOut();
      setTokenProbe({ status: "idle", message: "", details: null });
      setMeResult(null);
      setTenantResult(null);
      setFeedback({ kind: "success", text: "Signed out and session cleared." });
    } catch {
      setFeedback({ kind: "error", text: "Failed to sign out. Try again." });
    } finally {
      setSubmitting(false);
    }
  }

  async function handleVerifyJwtAndJwks() {
    setTokenProbe({ status: "loading", message: "Checking /api/auth/token and /api/auth/jwks...", details: null });
    try {
      const [tokenRes, jwksRes] = await Promise.all([
        fetch("/api/auth/token", { credentials: "include" }),
        fetch("/api/auth/jwks", { credentials: "include" }),
      ]);

      if (!jwksRes.ok) {
        setTokenProbe({
          status: "error",
          message: `JWKS endpoint returned HTTP ${jwksRes.status}.`,
          details: null,
        });
        return;
      }
      const jwksBody = (await jwksRes.json()) as { keys?: unknown[] };
      const jwksKeyCount = Array.isArray(jwksBody.keys) ? jwksBody.keys.length : 0;

      if (!tokenRes.ok) {
        setTokenProbe({
          status: "error",
          message: `Token endpoint returned HTTP ${tokenRes.status}. Sign in first to mint a short-lived JWT.`,
          details: null,
        });
        return;
      }

      const tokenBody = (await tokenRes.json()) as { token?: string };
      const meta = tokenBody.token ? decodeJwtMetadata(tokenBody.token) : null;
      if (!meta) {
        setTokenProbe({
          status: "error",
          message: "Received unexpected token payload from /api/auth/token.",
          details: null,
        });
        return;
      }

      setTokenProbe({
        status: "ready",
        message: "Asymmetric JWT and JWKS endpoint responded cleanly.",
        details: { jwksKeyCount, ...meta },
      });
    } catch {
      setTokenProbe({
        status: "error",
        message: "Could not reach local auth endpoints.",
        details: null,
      });
    }
  }

  async function handleCallCoreMe() {
    setMeLoading(true);
    const result = await fetchCoreMe();
    setMeResult(result);
    if (result.ok && result.data.memberships.length > 0 && !tenantIdInput.trim()) {
      setTenantIdInput(result.data.memberships[0].tenant_id);
    }
    setMeLoading(false);
  }

  async function handleCallTenantContext(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!tenantIdInput.trim()) {
      setTenantResult({
        ok: false,
        status: 400,
        requestId: "",
        error: {
          code: "BAD_REQUEST",
          message: "Enter a tenant UUID to test tenant authorization.",
          request_id: "",
        },
      });
      return;
    }
    setTenantLoading(true);
    const result = await fetchCoreTenantContext(tenantIdInput);
    setTenantResult(result);
    setTenantLoading(false);
  }

  const apiBaseUrl = getApiBaseUrl();

  return (
    <div className="shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      <header className="topbar">
        <div className="brand-lockup">
          <Image
            src={theme === "dark" ? "/brand/cuanih-logo-dark.svg" : "/brand/cuanih-logo-light.svg"}
            alt="CUANIH logo"
            width={156}
            height={42}
            priority
          />
          <span className="stage-tag">Auth &amp; JWKS Diagnostics</span>
        </div>

        <div className="topbar-controls">
          <Link href="/" className="btn-secondary btn-link">
            Back to Dashboard
          </Link>
          <button
            type="button"
            className="btn-secondary"
            onClick={toggleTheme}
            aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"}
          >
            {theme === "light" ? "Dark Mode" : "Light Mode"}
          </button>
        </div>
      </header>

      <main id="main-content" className="main-grid">
        <section className="intro-block cascade-reveal reveal-0" aria-labelledby="auth-page-title">
          <h1 id="auth-page-title" className="page-title">
            Identity and Go Core API Verification
          </h1>
          <p className="lead">
            Diagnostic workspace for verifying Better Auth sessions, EdDSA JWT minting, JWKS keys, CORS, and
            PostgreSQL tenant authorization.
          </p>
        </section>

        <div className="workspace-columns">
          <section className="card card-dense cascade-reveal reveal-1" aria-labelledby="auth-form-heading">
            <div className="card-header">
              <h2 id="auth-form-heading">
                <ScrambleText text={mode === "signin" ? "Account Sign In" : "Create Account"} durationMs={380} />
              </h2>
              <div
                className="tablist"
                role="tablist"
                aria-label="Authentication mode"
                onKeyDown={handleTabKeyDown}
              >
                <button
                  id="tab-signin"
                  type="button"
                  role="tab"
                  tabIndex={mode === "signin" ? 0 : -1}
                  aria-selected={mode === "signin"}
                  aria-controls="auth-form-panel"
                  className={mode === "signin" ? "tab active" : "tab"}
                  onClick={() => switchAuthMode("signin")}
                >
                  Sign In
                </button>
                <button
                  id="tab-signup"
                  type="button"
                  role="tab"
                  tabIndex={mode === "signup" ? 0 : -1}
                  aria-selected={mode === "signup"}
                  aria-controls="auth-form-panel"
                  className={mode === "signup" ? "tab active" : "tab"}
                  onClick={() => switchAuthMode("signup")}
                >
                  Create Account
                </button>
              </div>
            </div>

            <form
              id="auth-form-panel"
              role="tabpanel"
              aria-labelledby={mode === "signin" ? "tab-signin" : "tab-signup"}
              className="auth-form"
              onSubmit={handleSubmit}
              noValidate
            >
              {mode === "signup" && (
                <div className="field">
                  <label htmlFor="auth-name">Full Name</label>
                  <input
                    id="auth-name"
                    name="name"
                    type="text"
                    autoComplete="name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="Budi Santoso"
                    required
                  />
                </div>
              )}

              <div className="field">
                <label htmlFor="auth-email">Work Email</label>
                <input
                  id="auth-email"
                  name="email"
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="owner@toko.id"
                  required
                />
              </div>

              <PasswordField
                id="auth-password"
                name="password"
                label="Password"
                value={password}
                onChange={setPassword}
                visible={showPassword}
                onToggleVisible={() => setShowPassword((prev) => !prev)}
                autoComplete={mode === "signup" ? "new-password" : "current-password"}
                minLength={8}
              />

              {feedback && (
                <p
                  role={feedback.kind === "error" ? "alert" : "status"}
                  className={feedback.kind === "error" ? "alert alert-danger" : "alert alert-success"}
                >
                  {feedback.text}
                </p>
              )}

              <button type="submit" className="btn-primary" disabled={submitting}>
                {submitting
                  ? "Submitting..."
                  : mode === "signup"
                    ? "Create Local Account"
                    : "Sign In to Session"}
              </button>
            </form>
          </section>

          <div className="status-column">
            <section className="card cascade-reveal reveal-2" aria-labelledby="session-status-heading">
              <div className="card-header">
                <h2 id="session-status-heading">Session Status</h2>
                <span className={session ? "status-pill status-active" : "status-pill status-idle"}>
                  {sessionLoading ? "Checking" : session ? "Authenticated" : "Signed Out"}
                </span>
              </div>

              {sessionLoading ? (
                <p className="muted">Loading current session...</p>
              ) : sessionError ? (
                <p role="alert" className="alert alert-danger">
                  Session check failed: {sessionError.message}
                </p>
              ) : session ? (
                <div className="session-details">
                  <dl className="kv-list">
                    <div>
                      <dt>User ID (sub)</dt>
                      <dd className="mono">{session.user.id}</dd>
                    </div>
                    <div>
                      <dt>Email</dt>
                      <dd className="mono">{session.user.email}</dd>
                    </div>
                    <div>
                      <dt>Name</dt>
                      <dd>{session.user.name || "Not set"}</dd>
                    </div>
                    <div>
                      <dt>Session Expires</dt>
                      <dd className="mono">{new Date(session.session.expiresAt).toISOString()}</dd>
                    </div>
                  </dl>
                  <button
                    type="button"
                    className="btn-secondary"
                    onClick={handleSignOut}
                    disabled={submitting}
                  >
                    Sign Out
                  </button>
                </div>
              ) : (
                <p className="muted">
                  No active session. Sign in or create a local test account to verify Better Auth cookies and JWT
                  minting.
                </p>
              )}
            </section>

            <section className="card cascade-reveal reveal-3" aria-labelledby="stage4-heading">
              <div className="card-header">
                <h2 id="stage4-heading">Go Core API Handoff</h2>
                <span className="status-pill status-info">JWKS LIVE</span>
              </div>

              <p className="muted">
                Forwards a short-lived EdDSA JWT from <code className="mono">/api/auth/token</code> with{" "}
                <code className="mono">X-Request-ID</code> to <code className="mono">{apiBaseUrl}</code>.
              </p>

              <div className="action-row">
                <button
                  type="button"
                  className="btn-secondary"
                  onClick={handleVerifyJwtAndJwks}
                  disabled={!session || tokenProbe.status === "loading"}
                >
                  {tokenProbe.status === "loading" ? "Checking token..." : "Verify JWT and JWKS"}
                </button>

                <button
                  type="button"
                  className="btn-primary"
                  onClick={handleCallCoreMe}
                  disabled={!session || meLoading}
                >
                  {meLoading ? "Calling /api/v1/me..." : "Call Go /api/v1/me"}
                </button>
              </div>

              {tokenProbe.status === "error" && (
                <p role="alert" className="alert alert-danger">
                  {tokenProbe.message}
                </p>
              )}

              {tokenProbe.status === "ready" && tokenProbe.details && (
                <div className="probe-result">
                  <p className="alert alert-success">{tokenProbe.message}</p>
                  <dl className="kv-list">
                    <div>
                      <dt>JWKS Keys</dt>
                      <dd className="mono">{tokenProbe.details.jwksKeyCount}</dd>
                    </div>
                    <div>
                      <dt>Algorithm / kid</dt>
                      <dd className="mono">
                        {tokenProbe.details.alg} / {tokenProbe.details.kid}
                      </dd>
                    </div>
                    <div>
                      <dt>Issuer</dt>
                      <dd className="mono">{tokenProbe.details.iss}</dd>
                    </div>
                    <div>
                      <dt>Audience</dt>
                      <dd className="mono">{tokenProbe.details.aud}</dd>
                    </div>
                    <div>
                      <dt>Expires (UTC)</dt>
                      <dd className="mono">{tokenProbe.details.exp}</dd>
                    </div>
                  </dl>
                </div>
              )}

              {meResult && (
                <div className="probe-result">
                  {meResult.ok ? (
                    <>
                      <p className="alert alert-success">
                        HTTP {meResult.status} from /api/v1/me (Request ID: {meResult.requestId})
                      </p>
                      <dl className="kv-list">
                        <div>
                          <dt>Verified user_id</dt>
                          <dd className="mono">{meResult.data.user_id}</dd>
                        </div>
                        <div>
                          <dt>Memberships ({meResult.data.memberships.length})</dt>
                          <dd className="mono">
                            {meResult.data.memberships.length === 0
                              ? "None assigned yet"
                              : meResult.data.memberships
                                  .map((m) => `${m.tenant_name} (${m.role}, ${m.status}) [${m.tenant_id}]`)
                                  .join("; ")}
                          </dd>
                        </div>
                      </dl>
                    </>
                  ) : (
                    <p role="alert" className="alert alert-danger">
                      HTTP {meResult.status || "ERR"} [{meResult.error.code}]: {meResult.error.message}
                      {meResult.error.request_id ? ` (Request ID: ${meResult.error.request_id})` : ""}
                    </p>
                  )}
                </div>
              )}

              <form className="auth-form" onSubmit={handleCallTenantContext} noValidate>
                <div className="field">
                  <label htmlFor="tenant-id-input">Tenant ID for Context Check (UUID)</label>
                  <input
                    id="tenant-id-input"
                    name="tenantId"
                    type="text"
                    value={tenantIdInput}
                    onChange={(e) => setTenantIdInput(e.target.value)}
                    placeholder="00000000-0000-4000-8000-000000000000"
                  />
                </div>
                <button
                  type="submit"
                  className="btn-secondary"
                  disabled={!session || tenantLoading}
                >
                  {tenantLoading ? "Checking tenant..." : "Call Go /api/v1/tenants/{id}/context"}
                </button>
              </form>

              {tenantResult && (
                <div className="probe-result">
                  {tenantResult.ok ? (
                    <>
                      <p className="alert alert-success">
                        HTTP {tenantResult.status} authorized (Request ID: {tenantResult.requestId})
                      </p>
                      <dl className="kv-list">
                        <div>
                          <dt>Tenant</dt>
                          <dd>
                            {tenantResult.data.tenant_name} ({tenantResult.data.timezone},{" "}
                            {tenantResult.data.currency})
                          </dd>
                        </div>
                        <div>
                          <dt>PostgreSQL Role</dt>
                          <dd className="mono">{tenantResult.data.role}</dd>
                        </div>
                        <div>
                          <dt>Permissions</dt>
                          <dd className="mono">{tenantResult.data.permissions.join(", ")}</dd>
                        </div>
                        <div>
                          <dt>Server Time (UTC)</dt>
                          <dd className="mono">{tenantResult.data.server_time_utc}</dd>
                        </div>
                      </dl>
                    </>
                  ) : (
                    <p role="alert" className="alert alert-danger">
                      HTTP {tenantResult.status || "ERR"} [{tenantResult.error.code}]: {tenantResult.error.message}
                      {tenantResult.error.request_id ? ` (Request ID: ${tenantResult.error.request_id})` : ""}
                    </p>
                  )}
                </div>
              )}
            </section>
          </div>
        </div>
      </main>

      <footer className="footer">
        <span>CUANIH | Commerce, Unified Analytics &amp; Intelligence Hub</span>
        <span>Local-first authentication validation workspace</span>
      </footer>
    </div>
  );
}
