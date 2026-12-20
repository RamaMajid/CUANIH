"use client";

import Image from "next/image";
import Link from "next/link";
import { FormEvent, Suspense, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";

import { PasswordField } from "@/components/ui/password-field";
import { authClient } from "@/lib/auth-client";
import { applyTheme, readStoredTheme, ThemeMode } from "@/lib/theme";

function ResetPasswordInner() {
  const searchParams = useSearchParams();
  const token = (searchParams.get("token") ?? "").trim();
  const urlError = (searchParams.get("error") ?? "").trim();

  const [theme, setTheme] = useState<ThemeMode>("light");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [showNew, setShowNew] = useState(false);
  const [showConfirm, setShowConfirm] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [done, setDone] = useState(false);
  const [feedback, setFeedback] = useState<{ kind: "error" | "success"; text: string } | null>(
    urlError ? { kind: "error", text: "This password reset link is invalid or has expired." } : null,
  );

  useEffect(() => {
    const initial = readStoredTheme();
    applyTheme(initial);
    const id = window.requestAnimationFrame(() => setTheme(initial));
    return () => window.cancelAnimationFrame(id);
  }, []);

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFeedback(null);

    if (!token) {
      setFeedback({ kind: "error", text: "Missing reset token. Request a new password reset link from Sign In." });
      return;
    }
    if (newPassword.length < 8) {
      setFeedback({ kind: "error", text: "New password must be at least 8 characters long." });
      return;
    }
    if (newPassword !== confirmPassword) {
      setFeedback({ kind: "error", text: "Passwords do not match. Please re-enter both fields." });
      return;
    }

    setSubmitting(true);
    try {
      const res = await authClient.resetPassword({
        newPassword,
        token,
      });
      if (res.error) {
        setFeedback({ kind: "error", text: res.error.message ?? "Unable to reset password." });
        return;
      }
      setDone(true);
      setNewPassword("");
      setConfirmPassword("");
      setFeedback({ kind: "success", text: "Password updated. You can now sign in with your new password." });
    } catch {
      setFeedback({ kind: "error", text: "Unable to reach local authentication service." });
    } finally {
      setSubmitting(false);
    }
  }

  const logoSrc = theme === "light" ? "/brand/cuanih-logo-light.svg" : "/brand/cuanih-logo-dark.svg";

  return (
    <div className="auth-shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      <header className="auth-topbar">
        <Link href="/" className="btn-secondary">
          Back to Sign In
        </Link>
      </header>

      <main id="main-content" className="auth-stage">
        <article className="auth-card cascade-reveal reveal-0" aria-labelledby="reset-heading">
          <div className="auth-brand">
            <Image src={logoSrc} alt="CUANIH logo" width={168} height={46} priority />
            <p className="auth-tagline">Business clarity, made human.</p>
            <h1 id="reset-heading" className="auth-title">
              Set a new password
            </h1>
          </div>

          {feedback ? (
            <p
              className={feedback.kind === "error" ? "alert alert-danger" : "alert alert-success"}
              role={feedback.kind === "error" ? "alert" : "status"}
            >
              {feedback.text}
            </p>
          ) : null}

          {done ? (
            <div className="form-stack">
              <Link href="/" className="btn-primary">
                Continue to Sign In
              </Link>
            </div>
          ) : (
            <form className="auth-form" onSubmit={handleSubmit} noValidate>
              <PasswordField
                id="reset-new-password"
                label="New Password"
                value={newPassword}
                onChange={setNewPassword}
                visible={showNew}
                onToggleVisible={() => setShowNew((prev) => !prev)}
                autoComplete="new-password"
              />
              <PasswordField
                id="reset-confirm-password"
                label="Confirm New Password"
                value={confirmPassword}
                onChange={setConfirmPassword}
                visible={showConfirm}
                onToggleVisible={() => setShowConfirm((prev) => !prev)}
                autoComplete="new-password"
              />
              <button type="submit" className="btn-primary" disabled={submitting || !token}>
                {submitting ? "Updating Password..." : "Update Password"}
              </button>
            </form>
          )}

          <div className="auth-footer-link">
            <span>Local-first CUANIH</span>
            <Link href="/">Return to Workspace</Link>
          </div>
        </article>
      </main>
    </div>
  );
}

export default function ResetPasswordPage() {
  return (
    <Suspense
      fallback={
        <div className="auth-shell">
          <main className="auth-stage">
            <div className="empty-state" role="status">
              Loading password reset form...
            </div>
          </main>
        </div>
      }
    >
      <ResetPasswordInner />
    </Suspense>
  );
}
