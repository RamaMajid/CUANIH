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

