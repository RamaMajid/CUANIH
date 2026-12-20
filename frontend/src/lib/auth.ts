import { betterAuth } from "better-auth";
import { jwt } from "better-auth/plugins/jwt";
import { Pool } from "pg";

const DEFAULT_LOCAL_URL = "http://localhost:3000";
const DEFAULT_JWT_AUDIENCE = "cuanih-api";

function resolveBaseURL(): string {
  return (process.env.BETTER_AUTH_URL ?? DEFAULT_LOCAL_URL).trim();
}

function resolveSecret(): string {
  const secret = (process.env.BETTER_AUTH_SECRET ?? "").trim();
  const isBuildPhase = process.env.NEXT_PHASE === "phase-production-build";
  const isProduction = process.env.NODE_ENV === "production";

  if (!isBuildPhase && isProduction) {
    if (secret.length < 32 || secret.startsWith("change_me")) {
      throw new Error(
        "BETTER_AUTH_SECRET must be set to a strong secret (at least 32 characters) in production.",
      );
    }
  }

  return secret || "local_dev_only_fallback_secret_min_32_chars";
}

function resolveTrustedOrigins(baseURL: string): string[] {
  const configured = (process.env.BETTER_AUTH_TRUSTED_ORIGINS ?? "")
    .split(",")
    .map((origin) => origin.trim())
    .filter(Boolean);

  return Array.from(new Set([baseURL, ...configured]));
}

async function deliverAuthEmail(payload: {
  kind: "password_reset" | "email_verification";
  to: string;
  url: string;
}): Promise<void> {
  const webhookURL = (process.env.AUTH_EMAIL_WEBHOOK_URL ?? "").trim();
  if (webhookURL) {
    try {
      const headers: Record<string, string> = { "Content-Type": "application/json" };
      const webhookToken = (process.env.AUTH_EMAIL_WEBHOOK_TOKEN ?? "").trim();
      if (webhookToken) {
        headers.Authorization = `Bearer ${webhookToken}`;
      }
      await fetch(webhookURL, {
        method: "POST",
        headers,
        body: JSON.stringify({
          app: "CUANIH",
          kind: payload.kind,
          to: payload.to,
          url: payload.url,
          sentAtUtc: new Date().toISOString(),
        }),
      });
      return;
    } catch (err) {
      console.error("[CUANIH Auth] Failed to deliver auth email via webhook:", err);
    }
  }

  // Local-first fallback: never expose reset/verification tokens in HTTP responses.
  // In non-production local environments, operators can read the link from the server terminal.
  if (process.env.NODE_ENV !== "production") {
    console.info(`[CUANIH Local Auth] ${payload.kind} link for ${payload.to}: ${payload.url}`);
  } else {
    console.warn(
      `[CUANIH Auth] ${payload.kind} requested for ${payload.to}, but AUTH_EMAIL_WEBHOOK_URL is not configured.`,
    );
  }
}

const globalForPg = globalThis as unknown as {
  cuanihAuthPool?: Pool;
};

function getDatabasePool(): Pool {
  if (!globalForPg.cuanihAuthPool) {
    globalForPg.cuanihAuthPool = new Pool({
      connectionString: process.env.DATABASE_URL,
      max: 10,
      idleTimeoutMillis: 30_000,
      connectionTimeoutMillis: 5_000,
    });
  }
  return globalForPg.cuanihAuthPool;
}

const baseURL = resolveBaseURL();
const jwtIssuer = (process.env.JWT_ISSUER ?? baseURL).trim();
const jwtAudience = (process.env.JWT_AUDIENCE ?? DEFAULT_JWT_AUDIENCE).trim();
const useSecureCookies = baseURL.startsWith("https://");
const requireEmailVerification = (process.env.AUTH_REQUIRE_EMAIL_VERIFICATION ?? "").trim().toLowerCase() === "true";

export const auth = betterAuth({
  appName: "CUANIH",
  baseURL,
  secret: resolveSecret(),
  database: getDatabasePool(),
  trustedOrigins: resolveTrustedOrigins(baseURL),
  emailAndPassword: {
    enabled: true,
    minPasswordLength: 8,
    maxPasswordLength: 128,
    requireEmailVerification,
    async sendResetPassword({ user, url }) {
      await deliverAuthEmail({
        kind: "password_reset",
        to: user.email,
        url,
      });
    },
  },
  emailVerification: {
    sendOnSignUp: requireEmailVerification,
    autoSignInAfterVerification: true,
    async sendVerificationEmail({ user, url }) {
      await deliverAuthEmail({
        kind: "email_verification",
        to: user.email,
        url,
      });
    },
  },
  session: {
    expiresIn: 60 * 60 * 24 * 7,
    updateAge: 60 * 60 * 24,
  },
  rateLimit: {
    enabled: true,
    window: 60,
    max: 100,
    customRules: {
      "/sign-in/email": { window: 60, max: 5 },
      "/sign-up/email": { window: 60, max: 3 },
      "/request-password-reset": { window: 60, max: 3 },
      "/reset-password": { window: 60, max: 5 },
    },
  },
  advanced: {
    disableCSRFCheck: false,
    cookiePrefix: "cuanih",
    useSecureCookies,
    defaultCookieAttributes: {
      httpOnly: true,
      sameSite: "lax",
      path: "/",
    },
  },
  plugins: [
    jwt({
      jwks: {
        keyPairConfig: {
          alg: "EdDSA",
          crv: "Ed25519",
        },
      },
      jwt: {
        issuer: jwtIssuer,
        audience: jwtAudience,
        expirationTime: "10m",
        getSubject: ({ user }) => user.id,
        // Minimal identity payload only (ADR 0002): Go Core API resolves
        // tenant membership and RBAC roles from PostgreSQL on every request.
        definePayload: ({ user }) => ({
          email: user.email,
          name: user.name ?? null,
        }),
      },
    }),
  ],
});

export type AuthSession = typeof auth.$Infer.Session;
