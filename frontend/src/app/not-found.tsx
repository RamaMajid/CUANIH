"use client";

import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { authClient } from "@/lib/auth-client";
import { applyTheme, readStoredTheme, ThemeMode } from "@/lib/theme";

export default function NotFoundPage() {
  const router = useRouter();
  const { data: session } = authClient.useSession();
  const [theme, setTheme] = useState<ThemeMode>("light");

  useEffect(() => {
    const initial = readStoredTheme();
    applyTheme(initial);
    const id = window.requestAnimationFrame(() => setTheme(initial));
    return () => window.cancelAnimationFrame(id);
  }, []);

  function toggleTheme() {
    const next: ThemeMode = theme === "light" ? "dark" : "light";
    setTheme(next);
    applyTheme(next);
  }

  const logoSrc = theme === "light" ? "/brand/cuanih-logo-light.svg" : "/brand/cuanih-logo-dark.svg";

  return (
    <div className="auth-shell">
      <a href="#main-content" className="skip-link">
        Skip to main content
      </a>

      <header className="auth-topbar">
        <button
          type="button"
          className="btn-secondary"
          onClick={toggleTheme}
          aria-label={theme === "light" ? "Switch to dark theme" : "Switch to light theme"}
        >
          {theme === "light" ? "Dark Mode" : "Light Mode"}
        </button>
      </header>

      <main id="main-content" className="auth-stage">
        <section className="notfound-card cascade-reveal reveal-0" aria-labelledby="notfound-heading">
          <Image src={logoSrc} alt="CUANIH logo" width={164} height={46} priority />

          <span className="notfound-code">ERROR 404</span>

          <h1 id="notfound-heading" className="page-title">
            404: Page Not Found
          </h1>

          <p className="lead">
            The page you requested does not exist or may have moved. Return to your CUANIH workspace to continue
            managing your business operations.
          </p>

          <div className="notfound-actions">
            <Link href="/" className="btn-primary btn-link">
              {session ? "Back to Dashboard" : "Go Home"}
            </Link>
            <button type="button" className="btn-secondary" onClick={() => router.back()}>
              Go Back
            </button>
          </div>
        </section>
      </main>
    </div>
  );
}

