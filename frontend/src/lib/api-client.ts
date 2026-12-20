"use client";

export interface TenantMembershipSummary {
  tenant_id: string;
  tenant_name: string;
  role: "owner" | "staff" | "analyst";
  status: "active" | "suspended";
}

export interface MeResponse {
  user_id: string;
  email: string;
  display_name: string | null;
  memberships: TenantMembershipSummary[];
}

export interface TenantContextResponse {
  tenant_id: string;
  tenant_name: string;
  timezone: string;
  currency: string;
  role: "owner" | "staff" | "analyst";
  permissions: string[];
  server_time_utc: string;
}

export interface ApiErrorDetail {
  field: string;
  reason: string;
}

export interface ApiErrorBody {
  code: string;
  message: string;
  request_id: string;
  details?: ApiErrorDetail[];
}

export interface ApiErrorEnvelope {
  error: ApiErrorBody;
}

export type ApiResult<T> =
  | {
      ok: true;
      status: number;
      requestId: string;
      data: T;
    }
  | {
      ok: false;
      status: number;
      requestId: string;
      error: ApiErrorBody;
    };

const DEFAULT_API_BASE_URL = "http://localhost:8080";

export function getApiBaseUrl(): string {
  return (process.env.NEXT_PUBLIC_API_URL ?? DEFAULT_API_BASE_URL).replace(/\/+$/, "");
}

function createRequestId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

async function fetchBetterAuthJwt(): Promise<{ token: string } | { error: ApiErrorBody; status: number }> {
  const res = await fetch("/api/auth/token", {
    method: "GET",
    credentials: "include",
    cache: "no-store",
  });

  if (!res.ok) {
    return {
      status: res.status,
      error: {
        code: "UNAUTHORIZED",
        message: "Active session required to mint an authentication token.",
        request_id: "",
      },
    };
  }

  const body = (await res.json()) as { token?: unknown };
  if (typeof body.token !== "string" || body.token.trim() === "") {
    return {
      status: 401,
      error: {
        code: "UNAUTHORIZED",
        message: "Better Auth did not return a valid JWT.",
        request_id: "",
      },
    };
  }

  return { token: body.token };
}

function parseErrorEnvelope(raw: unknown, status: number, requestId: string): ApiErrorBody {
  if (
    typeof raw === "object" &&
    raw !== null &&
    "error" in raw &&
    typeof (raw as ApiErrorEnvelope).error === "object" &&
    (raw as ApiErrorEnvelope).error !== null
  ) {
    const errObj = (raw as ApiErrorEnvelope).error;
    return {
      code: typeof errObj.code === "string" ? errObj.code : mapStatusToCode(status),
      message: typeof errObj.message === "string" ? errObj.message : fallbackErrorMessage(status),
      request_id: typeof errObj.request_id === "string" && errObj.request_id ? errObj.request_id : requestId,
      details: Array.isArray(errObj.details) ? errObj.details : undefined,
    };
  }

  return {
    code: mapStatusToCode(status),
    message: fallbackErrorMessage(status),
    request_id: requestId,
  };
}

function mapStatusToCode(status: number): string {
  switch (status) {
    case 400:
      return "BAD_REQUEST";
    case 401:
      return "UNAUTHORIZED";
    case 403:
      return "FORBIDDEN";
    case 404:
      return "NOT_FOUND";
    case 503:
      return "SERVICE_UNAVAILABLE";
    default:
      return "INTERNAL_ERROR";
  }
}

function fallbackErrorMessage(status: number): string {
  switch (status) {
    case 400:
      return "The request parameters were rejected as invalid.";
    case 401:
      return "Your session token was rejected or expired. Sign in again.";
    case 403:
      return "Access denied for the requested tenant or role.";
    case 404:
      return "The requested resource was not found.";
    case 503:
      return "Core API dependencies are currently unavailable.";
    default:
      return "Unexpected error communicating with the Core API.";
  }
}

async function requestCoreApi<T>(path: string): Promise<ApiResult<T>> {
  const clientRequestId = createRequestId();

  let tokenResult: { token: string } | { error: ApiErrorBody; status: number };
  try {
    tokenResult = await fetchBetterAuthJwt();
  } catch {
    return {
      ok: false,
      status: 0,
      requestId: clientRequestId,
      error: {
        code: "NETWORK_ERROR",
        message: "Could not reach local Better Auth token endpoint.",
        request_id: clientRequestId,
      },
    };
  }

  if ("error" in tokenResult) {
    return {
      ok: false,
      status: tokenResult.status,
      requestId: clientRequestId,
      error: { ...tokenResult.error, request_id: clientRequestId },
    };
  }

  try {
    const response = await fetch(`${getApiBaseUrl()}${path}`, {
      method: "GET",
      headers: {
        Authorization: `Bearer ${tokenResult.token}`,
        "X-Request-ID": clientRequestId,
        Accept: "application/json",
      },
      cache: "no-store",
    });

    const echoedRequestId = response.headers.get("X-Request-ID") ?? clientRequestId;
    let parsedBody: unknown = null;
    try {
      parsedBody = await response.json();
    } catch {
      parsedBody = null;
    }

    if (!response.ok) {
      return {
        ok: false,
        status: response.status,
        requestId: echoedRequestId,
        error: parseErrorEnvelope(parsedBody, response.status, echoedRequestId),
      };
    }

    return {
      ok: true,
      status: response.status,
      requestId: echoedRequestId,
      data: parsedBody as T,
    };
  } catch {
    return {
      ok: false,
      status: 0,
      requestId: clientRequestId,
      error: {
        code: "NETWORK_ERROR",
        message: "Could not reach the Go Core API. Check that the backend is running and CORS allows this origin.",
        request_id: clientRequestId,
      },
    };
  }
}

export function fetchCoreMe(): Promise<ApiResult<MeResponse>> {
  return requestCoreApi<MeResponse>("/api/v1/me");
}

export function fetchCoreTenantContext(tenantId: string): Promise<ApiResult<TenantContextResponse>> {
  const encoded = encodeURIComponent(tenantId.trim());
  return requestCoreApi<TenantContextResponse>(`/api/v1/tenants/${encoded}/context`);
}

