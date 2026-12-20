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

export interface PageResponse<T> {
  items: T[];
  limit: number;
  offset: number;
  total: number;
}

export interface Product {
  id: string;
  tenant_id: string;
  name: string;
  kind: "product" | "service";
  category: string;
  sku: string | null;
  unit_of_measure: string;
  default_price: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface Capabilities {
  inventory: boolean;
}

export interface Customer {
  id: string;
  tenant_id: string;
  display_name: string;
  contact_info: string;
  status: string;
  created_at: string;
}

export interface Supplier {
  id: string;
  tenant_id: string;
  display_name: string;
  contact_info: string;
  status: string;
  created_at: string;
}

export interface PurchaseItem {
  id: string;
  purchase_id: string;
  product_id: string;
  quantity: string;
  unit_cost: string;
  line_total: string;
}

export interface Purchase {
  id: string;
  tenant_id: string;
  supplier_id: string | null;
  status: string;
  occurred_at: string;
  source_type: string;
  total_amount: string;
  currency_code: string;
  created_by: string;
  items?: PurchaseItem[];
}

export interface StockMovement {
  id: string;
  tenant_id: string;
  product_id: string;
  movement_type: string;
  quantity_delta: string;
  occurred_at: string;
  source_type: string;
  reference_id: string;
  created_by: string;
}

export interface DemandForecastResponse {
  tenant_id: string;
  product_id: string;
  dataset_version: string;
  data_origin: string;
  is_demo_or_synthetic: boolean;
  status: "ok" | "insufficient_data" | "rejected_leakage";
  model_version: string | null;
  horizon_days: number;
  observed_days: number;
  coverage_ratio: number;
  trend: {
    direction: string;
    recent_window_avg: number | null;
    prior_window_avg: number | null;
    change_percent: number | null;
  };
  evaluation: {
    split_strategy: string;
    train_days: number;
    holdout_days: number;
    baseline: { model_version: string; mae: number; rmse: number };
    candidate: { model_version: string; mae: number; rmse: number };
    selected_model: string;
    selection_reason: string;
  } | null;
  forecast: Array<{
    date: string;
    predicted_quantity: number;
    lower_bound: number;
    upper_bound: number;
  }>;
  limitations: string[];
}

export interface StockoutRiskResponse {
  tenant_id: string;
  product_id: string;
  status: "ok" | "capability_disabled" | "insufficient_data" | "rejected_leakage";
  risk_level: "low" | "medium" | "high" | "unknown";
  model_version: string | null;
  on_hand_quantity: number;
  projected_lead_time_demand: number | null;
  days_of_supply: number | null;
  reorder_point: number | null;
  suggested_reorder_quantity: number | null;
  requires_human_approval: boolean;
  assumptions: string[];
  limitations: string[];
}

export interface CashFlowForecastResponse {
  tenant_id: string;
  currency_code: string;
  data_origin: string;
  is_demo_or_synthetic: boolean;
  status: "ok" | "insufficient_data" | "rejected_leakage";
  model_version: string | null;
  horizon_days: number;
  observed_days: number;
  coverage_ratio: number;
  generated_at_utc: string;
  projected_negative_balance_days: number | null;
  evaluation: {
    split_strategy: string;
    train_days: number;
    holdout_days: number;
    baseline: { model_version: string; net_mae: number; net_rmse: number };
    candidate: { model_version: string; net_mae: number; net_rmse: number };
    selected_model: string;
    selection_reason: string;
  } | null;
  forecast: Array<{
    date: string;
    predicted_income: number;
    predicted_expense: number;
    predicted_net: number;
    net_lower_bound: number;
    net_upper_bound: number;
    projected_balance?: number | null;
  }>;
  limitations: string[];
}

export interface AnomalyCandidateItem {
  transaction_id: string;
  occurred_date: string;
  account_id: string;
  category_name: string;
  direction: "income" | "expense";
  amount: number;
  reason_code: string;
  peer_group: string;
  peer_median: number;
  robust_z_score?: number | null;
  explanation?: string;
}

export interface AnomalyDetectionResponse {
  tenant_id: string;
  currency_code: string;
  status: "ok" | "insufficient_data" | "rejected_leakage";
  model_version: string;
  review_status: string;
  is_definitive_fraud_claim: boolean;
  disclaimer: string;
  evaluated_transactions: number;
  candidates: AnomalyCandidateItem[];
  limitations: string[];
}

export interface DriftEvaluateResponse {
  tenant_id: string;
  model_version_id: string;
  feature_or_target_name: string;
  severity: "insufficient_data" | "none" | "warning" | "critical";
  psi: number | null;
  mean_z_shift: number | null;
  reference_missing_rate: number;
  current_missing_rate: number;
  missing_rate_delta: number;
  reference_valid_count: number;
  current_valid_count: number;
  auto_promotion_blocked: boolean;
  recommended_action: string;
  evaluated_at_utc: string;
}

export interface SaleItem {
  id: string;
  product_id: string;
  description: string;
  quantity: string;
  unit_price: string;
  line_total: string;
}

export interface Sale {
  id: string;
  tenant_id: string;
  customer_id: string | null;
  status: string;
  occurred_at: string;
  source_type: string;
  total_amount: string;
  currency_code: string;
  created_by: string;
  items?: SaleItem[];
}

export interface FinanceAccount {
  id: string;
  tenant_id: string;
  name: string;
  account_type: string;
  currency_code: string;
  opening_balance: string;
  status: string;
}

export interface FinanceCategory {
  id: string;
  tenant_id: string;
  name: string;
  category_type: "income" | "expense";
  status: string;
}

export interface FinanceTransaction {
  id: string;
  tenant_id: string;
  account_id: string;
  category_id: string;
  direction: "income" | "expense";
  amount: string;
  currency_code: string;
  occurred_at: string;
  source_type: string;
  reference_id: string;
  description: string;
  created_by: string;
}

export interface MetricDefinition {
  key: string;
  label: string;
  formula: string;
  unit: string;
  rules: string;
}

export interface AccountReconciliation {
  account_id: string;
  account_name: string;
  account_type: string;
  currency_code: string;
  opening_for_period: string;
  period_income: string;
  period_expense: string;
  period_net: string;
  closing_balance: string;
  balanced: boolean;
}

export interface CashFlowSummaryResponse {
  tenant_id: string;
  currency_code: string;
  window: {
    from_date: string;
    to_date: string;
    timezone: string;
    start_utc: string;
    end_utc_exclusive: string;
  };
  transaction_count: number;
  total_income: string;
  total_expense: string;
  net_cash_flow: string;
  reconciliation: {
    balanced: boolean;
    sum_account_period_net: string;
    summary_net_cash_flow: string;
    discrepancy: string;
    total_opening_for_period: string;
    total_closing_balance: string;
    accounts: AccountReconciliation[];
  };
  metric_definitions: MetricDefinition[];
}

export interface DataImportRecord {
  id: string;
  tenant_id: string;
  entity_type: string;
  source_name: string;
  source_type: string;
  content_sha256: string;
  status: string;
  total_rows: number;
  valid_rows: number;
  error_rows: number;
  imported_by: string;
  imported_at: string;
  replayed: boolean;
}

export interface ImportRowError {
  id: string;
  row_number: number;
  field_name: string;
  error_code: string;
  message: string;
}

export interface DatasetRecord {
  id: string;
  tenant_id: string;
  name: string;
  version: string;
  dataset_kind: string;
  data_origin: string;
  status: string;
  row_count: number;
  quality_report: Record<string, unknown>;
  created_at: string;
}

export interface ScenarioResult {
  id: string;
  scenario_id: string;
  status: "feasible" | "infeasible";
  summary: Record<string, unknown>;
  recommendations: unknown[];
  infeasibility_reasons: string[];
  autonomous_execution_blocked: boolean;
  created_at: string;
}

export interface ScenarioRecord {
  id: string;
  tenant_id: string;
  name: string;
  scenario_type: string;
  objective: string;
  assumptions: Record<string, unknown>;
  constraints: Record<string, unknown>;
  approval_status: "pending_approval" | "approved" | "rejected";
  approved_by: string | null;
  approved_at: string | null;
  approval_note: string;
  created_by: string;
  latest_result?: ScenarioResult | null;
  created_at: string;
}

export interface AnalystToolSpec {
  name: string;
  description: string;
  required_permission: string;
  read_only: boolean;
  allowed_params: string[];
}

export interface AnalystCitation {
  tool_name: string;
  source: string;
  date_range: string;
  data_freshness_utc: string;
  deterministic: boolean;
}

export interface AnalystMessage {
  id: string;
  role: "user" | "assistant" | "system";
  content: string;
  citations: AnalystCitation[];
  model_provider: string;
  model_name: string;
  created_at: string;
}

export interface AnalystToolExecution {
  id: string;
  tool_name: string;
  status: string;
  error_reason: string;
  duration_ms: number;
  output_summary: Record<string, unknown>;
}

export interface AnalystAskResponse {
  conversation_id: string;
  user_message: AnalystMessage;
  assistant_message: AnalystMessage;
  ollama_available: boolean;
  fallback_reason?: string;
  prompt_injection_detected: boolean;
  security_warnings: string[];
  citations: AnalystCitation[];
  tool_executions: AnalystToolExecution[];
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

export function createClientRequestId(): string {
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
    case 409:
      return "CONFLICT";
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
    case 409:
      return "The requested operation conflicts with existing state.";
    case 503:
      return "Core API dependencies are currently unavailable.";
    default:
      return "Unexpected error communicating with the Core API.";
  }
}

interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH";
  body?: unknown;
  headers?: Record<string, string>;
}

async function requestCoreApi<T>(path: string, options: RequestOptions = {}): Promise<ApiResult<T>> {
  const clientRequestId = createClientRequestId();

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

  const method = options.method ?? "GET";
  const headers: Record<string, string> = {
    Authorization: `Bearer ${tokenResult.token}`,
    "X-Request-ID": clientRequestId,
    Accept: "application/json",
    ...(options.headers ?? {}),
  };

  let serializedBody: string | undefined;
  if (options.body !== undefined) {
    headers["Content-Type"] = "application/json";
    serializedBody = JSON.stringify(options.body);
  }

  try {
    const response = await fetch(`${getApiBaseUrl()}${path}`, {
      method,
      headers,
      body: serializedBody,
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

function tenantPath(tenantId: string, suffix: string): string {
  return `/api/v1/tenants/${encodeURIComponent(tenantId.trim())}${suffix}`;
}

export function fetchCoreMe(): Promise<ApiResult<MeResponse>> {
  return requestCoreApi<MeResponse>("/api/v1/me");
}

export function fetchCoreTenantContext(tenantId: string): Promise<ApiResult<TenantContextResponse>> {
  return requestCoreApi<TenantContextResponse>(tenantPath(tenantId, "/context"));
}

export function listProducts(tenantId: string): Promise<ApiResult<PageResponse<Product>>> {
  return requestCoreApi<PageResponse<Product>>(tenantPath(tenantId, "/products?limit=50"));
}

export function createProduct(
  tenantId: string,
  payload: {
    name: string;
    kind: "product" | "service";
    category: string;
    sku: string;
    unit_of_measure: string;
    default_price: string;
  },
): Promise<ApiResult<Product>> {
  return requestCoreApi<Product>(tenantPath(tenantId, "/products"), {
    method: "POST",
    body: payload,
  });
}

export function listSales(tenantId: string): Promise<ApiResult<PageResponse<Sale>>> {
  return requestCoreApi<PageResponse<Sale>>(tenantPath(tenantId, "/sales?limit=50"));
}

export function createSale(
  tenantId: string,
  payload: {
    status: "completed";
    source_type: "manual";
    items: Array<{
      product_id: string;
      quantity: string;
      unit_price: string;
      discount?: string;
    }>;
  },
): Promise<ApiResult<Sale>> {
  return requestCoreApi<Sale>(tenantPath(tenantId, "/sales"), {
    method: "POST",
    body: payload,
  });
}

export function listFinanceAccounts(tenantId: string): Promise<ApiResult<PageResponse<FinanceAccount>>> {
  return requestCoreApi<PageResponse<FinanceAccount>>(tenantPath(tenantId, "/finance/accounts?limit=50"));
}

export function createFinanceAccount(
  tenantId: string,
  payload: {
    name: string;
    account_type: string;
    currency_code: string;
    opening_balance: string;
  },
): Promise<ApiResult<FinanceAccount>> {
  return requestCoreApi<FinanceAccount>(tenantPath(tenantId, "/finance/accounts"), {
    method: "POST",
    body: payload,
  });
}

export function listFinanceCategories(tenantId: string): Promise<ApiResult<PageResponse<FinanceCategory>>> {
  return requestCoreApi<PageResponse<FinanceCategory>>(tenantPath(tenantId, "/finance/categories?limit=50"));
}

export function createFinanceCategory(
  tenantId: string,
  payload: {
    name: string;
    category_type: "income" | "expense";
  },
): Promise<ApiResult<FinanceCategory>> {
  return requestCoreApi<FinanceCategory>(tenantPath(tenantId, "/finance/categories"), {
    method: "POST",
    body: payload,
  });
}

export function listFinanceTransactions(tenantId: string): Promise<ApiResult<PageResponse<FinanceTransaction>>> {
  return requestCoreApi<PageResponse<FinanceTransaction>>(tenantPath(tenantId, "/finance/transactions?limit=50"));
}

export function createFinanceTransaction(
  tenantId: string,
  payload: {
    account_id: string;
    category_id: string;
    direction: "income" | "expense";
    amount: string;
    currency_code: string;
    source_type: "manual";
    description: string;
  },
): Promise<ApiResult<FinanceTransaction>> {
  return requestCoreApi<FinanceTransaction>(tenantPath(tenantId, "/finance/transactions"), {
    method: "POST",
    body: payload,
  });
}

export function fetchCashFlowSummary(
  tenantId: string,
  fromDate: string,
  toDate: string,
): Promise<ApiResult<CashFlowSummaryResponse>> {
  const qs = new URLSearchParams({ from: fromDate, to: toDate }).toString();
  return requestCoreApi<CashFlowSummaryResponse>(tenantPath(tenantId, `/finance/cashflow-summary?${qs}`));
}

export function listImports(tenantId: string): Promise<ApiResult<PageResponse<DataImportRecord>>> {
  return requestCoreApi<PageResponse<DataImportRecord>>(tenantPath(tenantId, "/imports?limit=50"));
}

export function importCsv(
  tenantId: string,
  payload: {
    entity_type: "products" | "sales" | "purchases" | "financial_transactions";
    source_name: string;
    source_type: "import" | "demo";
    csv_content: string;
  },
  idempotencyKey: string,
): Promise<ApiResult<{ import: DataImportRecord; errors: ImportRowError[] }>> {
  return requestCoreApi<{ import: DataImportRecord; errors: ImportRowError[] }>(
    tenantPath(tenantId, "/imports/csv"),
    {
      method: "POST",
      body: payload,
      headers: { "Idempotency-Key": idempotencyKey },
    },
  );
}

export function listImportErrors(tenantId: string, importId: string): Promise<ApiResult<PageResponse<ImportRowError>>> {
  return requestCoreApi<PageResponse<ImportRowError>>(
    tenantPath(tenantId, `/imports/${encodeURIComponent(importId)}/errors?limit=100`),
  );
}

export function listDatasets(tenantId: string): Promise<ApiResult<PageResponse<DatasetRecord>>> {
  return requestCoreApi<PageResponse<DatasetRecord>>(tenantPath(tenantId, "/datasets?limit=50"));
}

export function listScenarios(tenantId: string): Promise<ApiResult<PageResponse<ScenarioRecord>>> {
  return requestCoreApi<PageResponse<ScenarioRecord>>(tenantPath(tenantId, "/scenarios?limit=50"));
}

export function createScenario(
  tenantId: string,
  payload: {
    name: string;
    scenario_type: "pricing_margin" | "cashflow_stress" | "restock_optimization" | "custom";
    objective: string;
    assumptions: Record<string, unknown>;
    constraints: Record<string, unknown>;
    result_status: "feasible" | "infeasible";
    summary: Record<string, unknown>;
    infeasibility_reasons: string[];
  },
): Promise<ApiResult<ScenarioRecord>> {
  return requestCoreApi<ScenarioRecord>(tenantPath(tenantId, "/scenarios"), {
    method: "POST",
    body: payload,
  });
}

export function decideScenario(
  tenantId: string,
  scenarioId: string,
  payload: { decision: "approved" | "rejected"; note: string },
): Promise<ApiResult<ScenarioRecord>> {
  return requestCoreApi<ScenarioRecord>(
    tenantPath(tenantId, `/scenarios/${encodeURIComponent(scenarioId)}/decision`),
    {
      method: "POST",
      body: payload,
    },
  );
}

export function listAnalystTools(tenantId: string): Promise<ApiResult<{ tools: AnalystToolSpec[] }>> {
  return requestCoreApi<{ tools: AnalystToolSpec[] }>(tenantPath(tenantId, "/analyst/tools"));
}

export function askAnalyst(
  tenantId: string,
  payload: {
    conversation_id?: string;
    question: string;
    requested_tools: Array<{ tool_name: string; arguments: Record<string, unknown> }>;
  },
): Promise<ApiResult<AnalystAskResponse>> {
  return requestCoreApi<AnalystAskResponse>(tenantPath(tenantId, "/analyst/ask"), {
    method: "POST",
    body: payload,
  });
}

export function getCapabilities(tenantId: string): Promise<ApiResult<Capabilities>> {
  return requestCoreApi<Capabilities>(tenantPath(tenantId, "/capabilities"));
}

export function updateCapabilities(tenantId: string, payload: Capabilities): Promise<ApiResult<Capabilities>> {
  return requestCoreApi<Capabilities>(tenantPath(tenantId, "/capabilities"), {
    method: "PUT",
    body: payload,
  });
}

export function listCustomers(tenantId: string): Promise<ApiResult<PageResponse<Customer>>> {
  return requestCoreApi<PageResponse<Customer>>(tenantPath(tenantId, "/customers?limit=50"));
}

export function createCustomer(
  tenantId: string,
  payload: { display_name: string; contact_info: string },
): Promise<ApiResult<Customer>> {
  return requestCoreApi<Customer>(tenantPath(tenantId, "/customers"), {
    method: "POST",
    body: payload,
  });
}

export function listSuppliers(tenantId: string): Promise<ApiResult<PageResponse<Supplier>>> {
  return requestCoreApi<PageResponse<Supplier>>(tenantPath(tenantId, "/suppliers?limit=50"));
}

export function createSupplier(
  tenantId: string,
  payload: { display_name: string; contact_info: string },
): Promise<ApiResult<Supplier>> {
  return requestCoreApi<Supplier>(tenantPath(tenantId, "/suppliers"), {
    method: "POST",
    body: payload,
  });
}

export function listPurchases(tenantId: string): Promise<ApiResult<PageResponse<Purchase>>> {
  return requestCoreApi<PageResponse<Purchase>>(tenantPath(tenantId, "/purchases?limit=50"));
}

export function createPurchase(
  tenantId: string,
  payload: {
    supplier_id?: string | null;
    status: "completed";
    source_type: "manual";
    items: Array<{ product_id: string; quantity: string; unit_cost: string }>;
  },
): Promise<ApiResult<Purchase>> {
  return requestCoreApi<Purchase>(tenantPath(tenantId, "/purchases"), {
    method: "POST",
    body: payload,
  });
}

export function listStockMovements(tenantId: string): Promise<ApiResult<PageResponse<StockMovement>>> {
  return requestCoreApi<PageResponse<StockMovement>>(tenantPath(tenantId, "/stock-movements?limit=50"));
}

export function createStockMovement(
  tenantId: string,
  payload: {
    product_id: string;
    movement_type: "in" | "out" | "adjustment";
    quantity_delta: string;
    source_type: "manual";
    reference_id: string;
  },
): Promise<ApiResult<StockMovement>> {
  return requestCoreApi<StockMovement>(tenantPath(tenantId, "/stock-movements"), {
    method: "POST",
    body: payload,
  });
}

export function evaluateDemandForecast(
  tenantId: string,
  payload: {
    product_id: string;
    reference_date: string;
    horizon_days: number;
    data_origin: "production" | "imported" | "demo";
    history: Array<{ date: string; quantity: number }>;
  },
): Promise<ApiResult<DemandForecastResponse>> {
  return requestCoreApi<DemandForecastResponse>(tenantPath(tenantId, "/intelligence/demand-forecast"), {
    method: "POST",
    body: payload,
  });
}

export function evaluateStockoutRisk(
  tenantId: string,
  payload: {
    product_id: string;
    reference_date: string;
    inventory_capability_enabled: boolean;
    on_hand_quantity: number;
    lead_time_days: number;
    data_origin: "production" | "imported" | "demo";
    history: Array<{ date: string; quantity: number }>;
  },
): Promise<ApiResult<StockoutRiskResponse>> {
  return requestCoreApi<StockoutRiskResponse>(tenantPath(tenantId, "/intelligence/stockout-risk"), {
    method: "POST",
    body: payload,
  });
}

export function evaluateCashFlowForecast(
  tenantId: string,
  payload: {
    currency_code: string;
    reference_date: string;
    horizon_days: number;
    opening_balance?: number;
    data_origin: "production" | "imported" | "demo";
    history: Array<{ date: string; income: number; expense: number }>;
  },
): Promise<ApiResult<CashFlowForecastResponse>> {
  return requestCoreApi<CashFlowForecastResponse>(tenantPath(tenantId, "/intelligence/cashflow-forecast"), {
    method: "POST",
    body: payload,
  });
}

export function evaluateAnomalyCandidates(
  tenantId: string,
  payload: {
    currency_code: string;
    reference_date: string;
    data_origin: "production" | "imported" | "demo";
    transactions: Array<{
      transaction_id: string;
      occurred_date: string;
      account_id: string;
      category_name: string;
      direction: "income" | "expense";
      amount: number;
    }>;
  },
): Promise<ApiResult<AnomalyDetectionResponse>> {
  return requestCoreApi<AnomalyDetectionResponse>(tenantPath(tenantId, "/intelligence/anomaly-candidates"), {
    method: "POST",
    body: payload,
  });
}

export function evaluateDrift(
  tenantId: string,
  payload: {
    model_version_id: string;
    feature_or_target_name: string;
    reference_values: number[];
    current_values: number[];
    min_samples?: number;
  },
): Promise<ApiResult<DriftEvaluateResponse>> {
  return requestCoreApi<DriftEvaluateResponse>(tenantPath(tenantId, "/intelligence/drift-evaluate"), {
    method: "POST",
    body: payload,
  });
}

// ---------- Tenant Onboarding & Team Management ----------

export interface TenantMember {
  user_id: string;
  email: string;
  name: string;
  role: "owner" | "staff" | "analyst";
  status: "active" | "suspended";
  created_at: string;
}

export function createTenant(payload: {
  name: string;
  timezone: string;
  currency_code: string;
}): Promise<ApiResult<TenantMembershipSummary>> {
  return requestCoreApi<TenantMembershipSummary>("/api/v1/tenants", {
    method: "POST",
    body: payload,
  });
}

export function listTenantMembers(
  tenantId: string,
): Promise<ApiResult<{ items: TenantMember[]; total: number }>> {
  return requestCoreApi<{ items: TenantMember[]; total: number }>(tenantPath(tenantId, "/members"));
}

export function addTenantMember(
  tenantId: string,
  payload: { email: string; role: "owner" | "staff" | "analyst" },
): Promise<ApiResult<TenantMember>> {
  return requestCoreApi<TenantMember>(tenantPath(tenantId, "/members"), {
    method: "POST",
    body: payload,
  });
}

export function updateTenantMember(
  tenantId: string,
  memberUserId: string,
  payload: { role?: "owner" | "staff" | "analyst"; status?: "active" | "suspended" },
): Promise<ApiResult<TenantMember>> {
  return requestCoreApi<TenantMember>(
    tenantPath(tenantId, `/members/${encodeURIComponent(memberUserId)}`),
    {
      method: "PATCH",
      body: payload,
    },
  );
}

// ---------- Commerce & Finance Mutations ----------

export function updateProduct(
  tenantId: string,
  productId: string,
  payload: {
    name?: string;
    category?: string;
    sku?: string;
    unit_of_measure?: string;
    default_price?: string;
    status?: "active" | "archived";
  },
): Promise<ApiResult<Product>> {
  return requestCoreApi<Product>(tenantPath(tenantId, `/products/${encodeURIComponent(productId)}`), {
    method: "PATCH",
    body: payload,
  });
}

export function updateCustomer(
  tenantId: string,
  customerId: string,
  payload: { display_name?: string; contact_info?: string; status?: "active" | "archived" },
): Promise<ApiResult<Customer>> {
  return requestCoreApi<Customer>(tenantPath(tenantId, `/customers/${encodeURIComponent(customerId)}`), {
    method: "PATCH",
    body: payload,
  });
}

export function updateSupplier(
  tenantId: string,
  supplierId: string,
  payload: { display_name?: string; contact_info?: string; status?: "active" | "archived" },
): Promise<ApiResult<Supplier>> {
  return requestCoreApi<Supplier>(tenantPath(tenantId, `/suppliers/${encodeURIComponent(supplierId)}`), {
    method: "PATCH",
    body: payload,
  });
}

export function updateFinanceAccount(
  tenantId: string,
  accountId: string,
  payload: { name?: string; account_type?: string; status?: "active" | "archived" },
): Promise<ApiResult<FinanceAccount>> {
  return requestCoreApi<FinanceAccount>(
    tenantPath(tenantId, `/finance/accounts/${encodeURIComponent(accountId)}`),
    {
      method: "PATCH",
      body: payload,
    },
  );
}

export function reverseFinanceTransaction(
  tenantId: string,
  transactionId: string,
  reason?: string,
): Promise<ApiResult<FinanceTransaction>> {
  return requestCoreApi<FinanceTransaction>(
    tenantPath(tenantId, `/finance/transactions/${encodeURIComponent(transactionId)}/reverse`),
    {
      method: "POST",
      body: reason ? { reason } : {},
    },
  );
}

// ---------- ModelOps Registry & Rollback ----------

export interface ModelVersionRecord {
  id: string;
  tenant_id: string;
  model_id: string;
  experiment_id: string;
  version: string;
  lifecycle_status: "candidate" | "staged" | "production" | "archived" | "rolled_back";
  dataset_ref: string;
  promotion_policy_passed: boolean;
  promoted_by: string | null;
  promoted_at_utc: string | null;
  rollback_target_version_id: string | null;
  created_at_utc: string;
}

export function listModelVersions(tenantId: string): Promise<ApiResult<ModelVersionRecord[]>> {
  return requestCoreApi<ModelVersionRecord[]>(tenantPath(tenantId, "/intelligence/model-versions"));
}

export function rollbackModelVersion(
  tenantId: string,
  versionId: string,
  reason: string,
): Promise<ApiResult<{ rolled_back_version: ModelVersionRecord; restored_production_version: ModelVersionRecord }>> {
  return requestCoreApi(
    tenantPath(tenantId, `/intelligence/model-versions/${encodeURIComponent(versionId)}/rollback`),
    {
      method: "POST",
      body: { reason },
    },
  );
}

// ---------- Owner-Only Tenant Backup & Restore ----------

export interface BackupSnapshotCounts {
  products: number;
  customers: number;
  suppliers: number;
  finance_accounts: number;
  finance_categories: number;
  finance_transactions: number;
}

export interface TenantBackupSnapshot {
  schema_version: string;
  exported_at_utc: string;
  tenant_id: string;
  tenant_name: string;
  checksum_sha256: string;
  counts: BackupSnapshotCounts;
  data: {
    products: Array<Record<string, unknown>>;
    customers: Array<Record<string, unknown>>;
    suppliers: Array<Record<string, unknown>>;
    finance_accounts: Array<Record<string, unknown>>;
    finance_categories: Array<Record<string, unknown>>;
    finance_transactions: Array<Record<string, unknown>>;
  };
}

export interface BackupRestoreResult {
  dry_run: boolean;
  verified: boolean;
  schema_version: string;
  snapshot_total: BackupSnapshotCounts;
  inserted: BackupSnapshotCounts;
  skipped: BackupSnapshotCounts;
}

export function exportTenantBackup(tenantId: string): Promise<ApiResult<TenantBackupSnapshot>> {
  return requestCoreApi<TenantBackupSnapshot>(tenantPath(tenantId, "/backup/export"));
}

export function restoreTenantBackup(
  tenantId: string,
  snapshot: TenantBackupSnapshot,
  dryRun: boolean,
  confirmed: boolean,
): Promise<ApiResult<BackupRestoreResult>> {
  return requestCoreApi<BackupRestoreResult>(tenantPath(tenantId, "/backup/restore"), {
    method: "POST",
    body: {
      snapshot,
      dry_run: dryRun,
      confirmed,
    },
  });
}
