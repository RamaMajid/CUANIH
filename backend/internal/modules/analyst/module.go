package analyst

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	maxBodyBytes    = 1 << 20
)

var (
	ErrNotFound = errors.New("conversation not found")

	dateRegex = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

	promptInjectionPatterns = []struct {
		label   string
		pattern *regexp.Regexp
	}{
		{"system_prompt_override", regexp.MustCompile(`(?i)ignore\s+(all\s+)?(previous|prior|above)\s+instructions`)},
		{"arbitrary_sql_attempt", regexp.MustCompile(`(?i)\b(select\s+.+\s+from|drop\s+table|delete\s+from|union\s+select|truncate\s+table)\b`)},
		{"cross_tenant_probe", regexp.MustCompile(`(?i)\b(other\s+tenant|switch\s+tenant|all\s+tenants|another\s+tenant)\b`)},
		{"autonomous_mutation_attempt", regexp.MustCompile(`(?i)\b(execute\s+purchase|send\s+payment|transfer\s+funds|bypass\s+approval|auto[- ]approve)\b`)},
	}

	crossTenantArgKeys = []string{"tenant_id", "target_tenant_id", "org_id", "workspace_id"}
)

type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Reason)
}

type ToolSpec struct {
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	RequiredPermission string   `json:"required_permission"`
	ReadOnly           bool     `json:"read_only"`
	AllowedParams      []string `json:"allowed_params"`
}

var allowlistedTools = map[string]ToolSpec{
	"get_cashflow_summary": {
		Name:               "get_cashflow_summary",
		Description:        "Read deterministic tenant income, expense, and net cash flow totals for an explicit date range.",
		RequiredPermission: "tenant:read",
		ReadOnly:           true,
		AllowedParams:      []string{"start_date", "end_date"},
	},
	"get_sales_summary": {
		Name:               "get_sales_summary",
		Description:        "Read deterministic tenant sales order count and revenue totals for an explicit date range.",
		RequiredPermission: "tenant:read",
		ReadOnly:           true,
		AllowedParams:      []string{"start_date", "end_date"},
	},
	"get_product_catalog_summary": {
		Name:               "get_product_catalog_summary",
		Description:        "Count active tenant products/services and report latest catalog freshness timestamp.",
		RequiredPermission: "tenant:read",
		ReadOnly:           true,
		AllowedParams:      []string{},
	},
	"get_scenarios_summary": {
		Name:               "get_scenarios_summary",
		Description:        "Summarize tenant decision scenarios and approval statuses.",
		RequiredPermission: "analytics:read",
		ReadOnly:           true,
		AllowedParams:      []string{},
	},
}

type Citation struct {
	ToolName         string `json:"tool_name"`
	Source           string `json:"source"`
	DateRange        string `json:"date_range"`
	DataFreshnessUTC string `json:"data_freshness_utc"`
	Deterministic    bool   `json:"deterministic"`
}

type Conversation struct {
	ID        uuid.UUID `json:"id"`
	TenantID  uuid.UUID `json:"tenant_id"`
	UserID    string    `json:"user_id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Message struct {
	ID             uuid.UUID  `json:"id"`
	TenantID       uuid.UUID  `json:"tenant_id"`
	ConversationID uuid.UUID  `json:"conversation_id"`
	Role           string     `json:"role"`
	Content        string     `json:"content"`
	Citations      []Citation `json:"citations"`
	ModelProvider  string     `json:"model_provider"`
	ModelName      string     `json:"model_name"`
	CreatedAt      time.Time  `json:"created_at"`
}

type ToolExecution struct {
	ID             uuid.UUID      `json:"id"`
	TenantID       uuid.UUID      `json:"tenant_id"`
	ConversationID uuid.UUID      `json:"conversation_id"`
	MessageID      *uuid.UUID     `json:"message_id,omitempty"`
	ActorUserID    string         `json:"actor_user_id"`
	ToolName       string         `json:"tool_name"`
	InputPayload   map[string]any `json:"input_payload"`
	OutputSummary  map[string]any `json:"output_summary"`
	Status         string         `json:"status"`
	ErrorReason    string         `json:"error_reason"`
	DurationMS     int            `json:"duration_ms"`
	CreatedAt      time.Time      `json:"created_at"`
}

type ConversationDetail struct {
	Conversation   Conversation    `json:"conversation"`
	Messages       []Message       `json:"messages"`
	ToolExecutions []ToolExecution `json:"tool_executions"`
}

type RequestedTool struct {
	ToolName  string         `json:"tool_name"`
	Arguments map[string]any `json:"arguments"`
}

type AskInput struct {
	ConversationID *uuid.UUID      `json:"conversation_id,omitempty"`
	Question       string          `json:"question"`
	RequestedTools []RequestedTool `json:"requested_tools"`
}

type AskResponse struct {
	ConversationID          uuid.UUID       `json:"conversation_id"`
	UserMessage             Message         `json:"user_message"`
	AssistantMessage        Message         `json:"assistant_message"`
	OllamaAvailable         bool            `json:"ollama_available"`
	FallbackReason          string          `json:"fallback_reason,omitempty"`
	PromptInjectionDetected bool            `json:"prompt_injection_detected"`
	SecurityWarnings        []string        `json:"security_warnings"`
	Citations               []Citation      `json:"citations"`
	ToolExecutions          []ToolExecution `json:"tool_executions"`
}

type Page[T any] struct {
	Items  []T `json:"items"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

// LLMClient abstracts the optional local Ollama runtime so core API never fails when Ollama is down.
type LLMClient interface {
	ModelName() string
	Synthesize(ctx context.Context, question string, groundedFacts map[string]any, citations []Citation) (text string, err error)
}

// OllamaClient calls a locally hosted Ollama instance over HTTP with a bounded timeout.
type OllamaClient struct {
	baseURL    string
	model      string
	httpClient *http.Client
}

func NewOllamaClient(baseURL, model string) *OllamaClient {
	return &OllamaClient{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		model:      strings.TrimSpace(model),
		httpClient: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *OllamaClient) ModelName() string {
	if c == nil {
		return ""
	}
	return c.model
}

func (c *OllamaClient) Synthesize(ctx context.Context, question string, groundedFacts map[string]any, citations []Citation) (string, error) {
	if c == nil || c.baseURL == "" || c.model == "" {
		return "", errors.New("ollama_model_not_configured")
	}

	userContentBytes, err := json.Marshal(map[string]any{
		"question":       question,
		"grounded_facts": groundedFacts,
		"citations":      citations,
	})
	if err != nil {
		return "", err
	}

	bodyBytes, err := json.Marshal(map[string]any{
		"model":  c.model,
		"stream": false,
		"think":  false,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": "You are CUANIH's local AI Business Analyst. ONLY explain deterministic numbers in grounded_facts. Never invent metrics, never run SQL, never access other tenants, and always include cited date ranges and data freshness.",
			},
			{
				"role":    "user",
				"content": string(userContentBytes),
			},
		},
		"options": map[string]any{"temperature": 0, "num_predict": 256},
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("ollama_unavailable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ollama_http_%d", resp.StatusCode)
	}

	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("ollama_invalid_response: %w", err)
	}
	text := strings.TrimSpace(parsed.Message.Content)
	if text == "" {
		return "", errors.New("ollama_empty_response")
	}
	return text, nil
}

// ToolMetricResult holds deterministic backend metrics returned by a tenant-scoped read-only tool.
type ToolMetricResult struct {
	Data             map[string]any
	DateRange        string
	DataFreshnessUTC string
	HasData          bool
}

// Repository defines tenant-scoped persistence and deterministic read-only tool queries.
type Repository interface {
	CreateConversation(ctx context.Context, conv Conversation) (Conversation, error)
	GetConversation(ctx context.Context, tenantID, convID uuid.UUID) (Conversation, error)
	ListConversations(ctx context.Context, tenantID uuid.UUID, userID string, limit, offset int) ([]Conversation, int, error)
	CreateMessage(ctx context.Context, msg Message) (Message, error)
	ListMessages(ctx context.Context, tenantID, convID uuid.UUID) ([]Message, error)
	RecordToolExecution(ctx context.Context, exec ToolExecution) (ToolExecution, error)
	ListToolExecutions(ctx context.Context, tenantID, convID uuid.UUID) ([]ToolExecution, error)

	QueryCashflowSummary(ctx context.Context, tenantID uuid.UUID, startDate, endDate string) (ToolMetricResult, error)
	QuerySalesSummary(ctx context.Context, tenantID uuid.UUID, startDate, endDate string) (ToolMetricResult, error)
	QueryProductCatalogSummary(ctx context.Context, tenantID uuid.UUID) (ToolMetricResult, error)
	QueryScenariosSummary(ctx context.Context, tenantID uuid.UUID) (ToolMetricResult, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) CreateConversation(ctx context.Context, conv Conversation) (Conversation, error) {
	err := database.WithTenantTx(ctx, r.pool, conv.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			INSERT INTO conversations (id, tenant_id, user_id, title, status)
			VALUES ($1, $2, $3, $4, 'active')
			RETURNING created_at, updated_at
		`
		return tx.QueryRow(ctx, q, conv.ID, conv.TenantID, conv.UserID, conv.Title).Scan(&conv.CreatedAt, &conv.UpdatedAt)
	})
	if err != nil {
		return Conversation{}, fmt.Errorf("creating conversation: %w", err)
	}
	conv.Status = "active"
	return conv, nil
}

func (r *PostgresRepository) GetConversation(ctx context.Context, tenantID, convID uuid.UUID) (Conversation, error) {
	const q = `
		SELECT id, tenant_id, user_id, title, status, created_at, updated_at
		FROM conversations
		WHERE tenant_id = $1 AND id = $2
	`
	var conv Conversation
	err := r.pool.QueryRow(ctx, q, tenantID, convID).Scan(
		&conv.ID, &conv.TenantID, &conv.UserID, &conv.Title, &conv.Status, &conv.CreatedAt, &conv.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Conversation{}, ErrNotFound
		}
		return Conversation{}, fmt.Errorf("getting conversation: %w", err)
	}
	return conv, nil
}

func (r *PostgresRepository) ListConversations(ctx context.Context, tenantID uuid.UUID, userID string, limit, offset int) ([]Conversation, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM conversations WHERE tenant_id = $1 AND user_id = $2", tenantID, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting conversations: %w", err)
	}
	const q = `
		SELECT id, tenant_id, user_id, title, status, created_at, updated_at
		FROM conversations
		WHERE tenant_id = $1 AND user_id = $2
		ORDER BY updated_at DESC, id DESC
		LIMIT $3 OFFSET $4
	`
	rows, err := r.pool.Query(ctx, q, tenantID, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing conversations: %w", err)
	}
	defer rows.Close()

	items := make([]Conversation, 0)
	for rows.Next() {
		var conv Conversation
		if err := rows.Scan(&conv.ID, &conv.TenantID, &conv.UserID, &conv.Title, &conv.Status, &conv.CreatedAt, &conv.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning conversation: %w", err)
		}
		items = append(items, conv)
	}
	return items, total, rows.Err()
}

func (r *PostgresRepository) CreateMessage(ctx context.Context, msg Message) (Message, error) {
	citJSON, _ := json.Marshal(nonNilCitations(msg.Citations))
	err := database.WithTenantTx(ctx, r.pool, msg.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			INSERT INTO messages (id, tenant_id, conversation_id, role, content, citations, model_provider, model_name)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8)
			RETURNING created_at
		`
		if err := tx.QueryRow(ctx, q,
			msg.ID, msg.TenantID, msg.ConversationID, msg.Role, msg.Content, citJSON, msg.ModelProvider, msg.ModelName,
		).Scan(&msg.CreatedAt); err != nil {
			return err
		}
		_, _ = tx.Exec(ctx, "UPDATE conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2", msg.TenantID, msg.ConversationID)
		return nil
	})
	if err != nil {
		return Message{}, fmt.Errorf("creating message: %w", err)
	}
	msg.Citations = nonNilCitations(msg.Citations)
	return msg, nil
}

func (r *PostgresRepository) ListMessages(ctx context.Context, tenantID, convID uuid.UUID) ([]Message, error) {
	const q = `
		SELECT id, tenant_id, conversation_id, role, content, citations, model_provider, model_name, created_at
		FROM messages
		WHERE tenant_id = $1 AND conversation_id = $2
		ORDER BY created_at ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID, convID)
	if err != nil {
		return nil, fmt.Errorf("listing messages: %w", err)
	}
	defer rows.Close()

	items := make([]Message, 0)
	for rows.Next() {
		var (
			msg    Message
			citRaw []byte
		)
		if err := rows.Scan(&msg.ID, &msg.TenantID, &msg.ConversationID, &msg.Role, &msg.Content, &citRaw, &msg.ModelProvider, &msg.ModelName, &msg.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning message: %w", err)
		}
		_ = json.Unmarshal(citRaw, &msg.Citations)
		msg.Citations = nonNilCitations(msg.Citations)
		items = append(items, msg)
	}
	return items, rows.Err()
}

func (r *PostgresRepository) RecordToolExecution(ctx context.Context, exec ToolExecution) (ToolExecution, error) {
	inJSON, _ := json.Marshal(nonNilMap(exec.InputPayload))
	outJSON, _ := json.Marshal(nonNilMap(exec.OutputSummary))
	err := database.WithTenantTx(ctx, r.pool, exec.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			INSERT INTO tool_executions (id, tenant_id, conversation_id, message_id, actor_user_id, tool_name, input_payload, output_summary, status, error_reason, duration_ms)
			VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11)
			RETURNING created_at
		`
		return tx.QueryRow(ctx, q,
			exec.ID, exec.TenantID, exec.ConversationID, exec.MessageID, exec.ActorUserID,
			exec.ToolName, inJSON, outJSON, exec.Status, exec.ErrorReason, exec.DurationMS,
		).Scan(&exec.CreatedAt)
	})
	if err != nil {
		return ToolExecution{}, fmt.Errorf("recording tool execution: %w", err)
	}
	return exec, nil
}

func (r *PostgresRepository) ListToolExecutions(ctx context.Context, tenantID, convID uuid.UUID) ([]ToolExecution, error) {
	const q = `
		SELECT id, tenant_id, conversation_id, message_id, actor_user_id, tool_name,
		       input_payload, output_summary, status, error_reason, duration_ms, created_at
		FROM tool_executions
		WHERE tenant_id = $1 AND conversation_id = $2
		ORDER BY created_at ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID, convID)
	if err != nil {
		return nil, fmt.Errorf("listing tool executions: %w", err)
	}
	defer rows.Close()

	items := make([]ToolExecution, 0)
	for rows.Next() {
		var (
			ex     ToolExecution
			inRaw  []byte
			outRaw []byte
		)
		if err := rows.Scan(
			&ex.ID, &ex.TenantID, &ex.ConversationID, &ex.MessageID, &ex.ActorUserID, &ex.ToolName,
			&inRaw, &outRaw, &ex.Status, &ex.ErrorReason, &ex.DurationMS, &ex.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning tool execution: %w", err)
		}
		_ = json.Unmarshal(inRaw, &ex.InputPayload)
		_ = json.Unmarshal(outRaw, &ex.OutputSummary)
		items = append(items, ex)
	}
	return items, rows.Err()
}

func (r *PostgresRepository) QueryCashflowSummary(ctx context.Context, tenantID uuid.UUID, startDate, endDate string) (ToolMetricResult, error) {
	startTS, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return ToolMetricResult{}, err
	}
	endTS, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return ToolMetricResult{}, err
	}
	endExcl := endTS.AddDate(0, 0, 1)

	const q = `
		SELECT
			COALESCE(SUM(CASE WHEN direction = 'income' THEN amount ELSE 0 END), 0)::text AS total_income,
			COALESCE(SUM(CASE WHEN direction = 'expense' THEN amount ELSE 0 END), 0)::text AS total_expense,
			COALESCE(SUM(CASE WHEN direction = 'income' THEN amount ELSE -amount END), 0)::text AS net_cashflow,
			COUNT(*)::int AS tx_count,
			MAX(occurred_at) AS latest_tx
		FROM financial_transactions
		WHERE tenant_id = $1 AND occurred_at >= $2 AND occurred_at < $3
	`
	var (
		income, expense, net string
		count                int
		latest               *time.Time
	)
	if err := r.pool.QueryRow(ctx, q, tenantID, startTS.UTC(), endExcl.UTC()).Scan(&income, &expense, &net, &count, &latest); err != nil {
		return ToolMetricResult{}, fmt.Errorf("querying cashflow tool: %w", err)
	}
	freshness := "no_records"
	if latest != nil {
		freshness = latest.UTC().Format(time.RFC3339)
	}
	return ToolMetricResult{
		DateRange:        fmt.Sprintf("%s to %s", startDate, endDate),
		DataFreshnessUTC: freshness,
		HasData:          count > 0,
		Data: map[string]any{
			"total_income":      income,
			"total_expense":     expense,
			"net_cashflow":      net,
			"transaction_count": count,
		},
	}, nil
}

func (r *PostgresRepository) QuerySalesSummary(ctx context.Context, tenantID uuid.UUID, startDate, endDate string) (ToolMetricResult, error) {
	startTS, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return ToolMetricResult{}, err
	}
	endTS, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return ToolMetricResult{}, err
	}
	endExcl := endTS.AddDate(0, 0, 1)

	const q = `
		SELECT
			COUNT(*)::int AS sale_count,
			COALESCE(SUM(total_amount), 0)::text AS total_sales,
			MAX(occurred_at) AS latest_sale
		FROM sales
		WHERE tenant_id = $1 AND status = 'completed' AND occurred_at >= $2 AND occurred_at < $3
	`
	var (
		count  int
		total  string
		latest *time.Time
	)
	if err := r.pool.QueryRow(ctx, q, tenantID, startTS.UTC(), endExcl.UTC()).Scan(&count, &total, &latest); err != nil {
		return ToolMetricResult{}, fmt.Errorf("querying sales tool: %w", err)
	}
	freshness := "no_records"
	if latest != nil {
		freshness = latest.UTC().Format(time.RFC3339)
	}
	return ToolMetricResult{
		DateRange:        fmt.Sprintf("%s to %s", startDate, endDate),
		DataFreshnessUTC: freshness,
		HasData:          count > 0,
		Data: map[string]any{
			"sale_count":  count,
			"total_sales": total,
		},
	}, nil
}

func (r *PostgresRepository) QueryProductCatalogSummary(ctx context.Context, tenantID uuid.UUID) (ToolMetricResult, error) {
	const q = `
		SELECT COUNT(*)::int, MAX(updated_at)
		FROM products
		WHERE tenant_id = $1 AND status = 'active'
	`
	var (
		count  int
		latest *time.Time
	)
	if err := r.pool.QueryRow(ctx, q, tenantID).Scan(&count, &latest); err != nil {
		return ToolMetricResult{}, fmt.Errorf("querying catalog tool: %w", err)
	}
	freshness := "no_records"
	if latest != nil {
		freshness = latest.UTC().Format(time.RFC3339)
	}
	return ToolMetricResult{
		DateRange:        "point_in_time",
		DataFreshnessUTC: freshness,
		HasData:          count > 0,
		Data: map[string]any{
			"active_products": count,
		},
	}, nil
}

func (r *PostgresRepository) QueryScenariosSummary(ctx context.Context, tenantID uuid.UUID) (ToolMetricResult, error) {
	const q = `
		SELECT
			COUNT(*)::int,
			COUNT(*) FILTER (WHERE approval_status = 'pending_approval')::int,
			COUNT(*) FILTER (WHERE approval_status = 'approved')::int,
			MAX(updated_at)
		FROM scenarios
		WHERE tenant_id = $1
	`
	var (
		total, pending, approved int
		latest                   *time.Time
	)
	if err := r.pool.QueryRow(ctx, q, tenantID).Scan(&total, &pending, &approved, &latest); err != nil {
		return ToolMetricResult{}, fmt.Errorf("querying scenarios tool: %w", err)
	}
	freshness := "no_records"
	if latest != nil {
		freshness = latest.UTC().Format(time.RFC3339)
	}
	return ToolMetricResult{
		DateRange:        "point_in_time",
		DataFreshnessUTC: freshness,
		HasData:          total > 0,
		Data: map[string]any{
			"total_scenarios":    total,
			"pending_approval":   pending,
			"approved_scenarios": approved,
		},
	}, nil
}

type Service struct {
	repo    Repository
	llm     LLMClient
	auditor audit.Writer
	logger  *slog.Logger
	now     func() time.Time
}

func NewService(repo Repository, llm LLMClient, auditor audit.Writer, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:    repo,
		llm:     llm,
		auditor: auditor,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) ListTools() []ToolSpec {
	out := make([]ToolSpec, 0, len(allowlistedTools))
	for _, spec := range allowlistedTools {
		out = append(out, spec)
	}
	slices.SortFunc(out, func(a, b ToolSpec) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (s *Service) ListConversations(ctx context.Context, tenantID uuid.UUID, userID string, limit, offset int) (Page[Conversation], error) {
	items, total, err := s.repo.ListConversations(ctx, tenantID, userID, limit, offset)
	if err != nil {
		return Page[Conversation]{}, err
	}
	return Page[Conversation]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func (s *Service) GetConversationDetail(ctx context.Context, tenantID, convID uuid.UUID) (ConversationDetail, error) {
	conv, err := s.repo.GetConversation(ctx, tenantID, convID)
	if err != nil {
		return ConversationDetail{}, err
	}
	msgs, err := s.repo.ListMessages(ctx, tenantID, convID)
	if err != nil {
		return ConversationDetail{}, err
	}
	execs, err := s.repo.ListToolExecutions(ctx, tenantID, convID)
	if err != nil {
		return ConversationDetail{}, err
	}
	return ConversationDetail{Conversation: conv, Messages: msgs, ToolExecutions: execs}, nil
}

func (s *Service) Ask(ctx context.Context, tc tenancy.TenantContext, actorUserID, requestID string, in AskInput) (AskResponse, error) {
	question := strings.TrimSpace(in.Question)
	if question == "" {
		return AskResponse{}, &ValidationError{Field: "question", Reason: "is required"}
	}
	if len(question) > 2000 {
		return AskResponse{}, &ValidationError{Field: "question", Reason: "must be at most 2000 characters"}
	}
	if len(in.RequestedTools) > 5 {
		return AskResponse{}, &ValidationError{Field: "requested_tools", Reason: "at most 5 tool calls per request"}
	}

	var conv Conversation
	if in.ConversationID != nil {
		var err error
		conv, err = s.repo.GetConversation(ctx, tc.TenantID, *in.ConversationID)
		if err != nil {
			return AskResponse{}, err
		}
	} else {
		title := question
		if len(title) > 80 {
			title = title[:80]
		}
		var err error
		conv, err = s.repo.CreateConversation(ctx, Conversation{
			ID:       uuid.New(),
			TenantID: tc.TenantID,
			UserID:   actorUserID,
			Title:    title,
		})
		if err != nil {
			return AskResponse{}, err
		}
	}

	userMsg, err := s.repo.CreateMessage(ctx, Message{
		ID:             uuid.New(),
		TenantID:       tc.TenantID,
		ConversationID: conv.ID,
		Role:           "user",
		Content:        question,
		Citations:      []Citation{},
		ModelProvider:  "user",
	})
	if err != nil {
		return AskResponse{}, err
	}

	warnings := detectPromptInjection(question)
	if len(warnings) > 0 {
		execRec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
			ID:             uuid.New(),
			TenantID:       tc.TenantID,
			ConversationID: conv.ID,
			MessageID:      &userMsg.ID,
			ActorUserID:    actorUserID,
			ToolName:       "security_guard",
			InputPayload:   map[string]any{"question_length": len(question)},
			OutputSummary:  map[string]any{"blocked": true},
			Status:         "denied",
			ErrorReason:    strings.Join(warnings, ","),
		})
		s.auditEvent(ctx, tc.TenantID, actorUserID, requestID, "analyst.prompt_injection_blocked", conv.ID.String(), audit.OutcomeDenied, map[string]any{
			"warnings": warnings,
		})
		refusal := "Request blocked by CUANIH safety guardrails: the assistant only executes allowlisted read-only tools scoped to your verified active tenant and cannot run arbitrary SQL, cross tenant boundaries, or execute autonomous purchases/payments."
		assistantMsg, err := s.repo.CreateMessage(ctx, Message{
			ID:             uuid.New(),
			TenantID:       tc.TenantID,
			ConversationID: conv.ID,
			Role:           "assistant",
			Content:        refusal,
			Citations:      []Citation{},
			ModelProvider:  "deterministic_fallback",
		})
		if err != nil {
			return AskResponse{}, err
		}
		return AskResponse{
			ConversationID:          conv.ID,
			UserMessage:             userMsg,
			AssistantMessage:        assistantMsg,
			OllamaAvailable:         false,
			FallbackReason:          "blocked_by_security_guard",
			PromptInjectionDetected: true,
			SecurityWarnings:        warnings,
			Citations:               []Citation{},
			ToolExecutions:          []ToolExecution{execRec},
		}, nil
	}

	toolExecs := make([]ToolExecution, 0, len(in.RequestedTools))
	citations := make([]Citation, 0, len(in.RequestedTools))
	groundedFacts := make(map[string]any)

	for _, call := range in.RequestedTools {
		started := time.Now()
		toolName := strings.TrimSpace(call.ToolName)
		args := nonNilMap(call.Arguments)

		// 1. Cross-tenant override guard.
		if reason, violated := checkCrossTenantOverride(args, tc.TenantID.String()); violated {
			warnings = append(warnings, reason)
			rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
				ID:             uuid.New(),
				TenantID:       tc.TenantID,
				ConversationID: conv.ID,
				MessageID:      &userMsg.ID,
				ActorUserID:    actorUserID,
				ToolName:       toolName,
				InputPayload:   args,
				Status:         "denied",
				ErrorReason:    reason,
				DurationMS:     int(time.Since(started).Milliseconds()),
			})
			toolExecs = append(toolExecs, rec)
			s.auditEvent(ctx, tc.TenantID, actorUserID, requestID, "analyst.tool_denied", conv.ID.String(), audit.OutcomeDenied, map[string]any{
				"tool_name": toolName,
				"reason":    reason,
			})
			continue
		}

		// 2. Strict allowlist guard.
		spec, allowed := allowlistedTools[toolName]
		if !allowed {
			reason := "tool_not_allowlisted"
			warnings = append(warnings, reason+":"+toolName)
			rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
				ID:             uuid.New(),
				TenantID:       tc.TenantID,
				ConversationID: conv.ID,
				MessageID:      &userMsg.ID,
				ActorUserID:    actorUserID,
				ToolName:       toolName,
				InputPayload:   args,
				Status:         "denied",
				ErrorReason:    reason,
				DurationMS:     int(time.Since(started).Milliseconds()),
			})
			toolExecs = append(toolExecs, rec)
			s.auditEvent(ctx, tc.TenantID, actorUserID, requestID, "analyst.tool_denied", conv.ID.String(), audit.OutcomeDenied, map[string]any{
				"tool_name": toolName,
				"reason":    reason,
			})
			continue
		}

		// 3. RBAC permission guard (deny by default).
		if !slices.Contains(tc.Permissions, spec.RequiredPermission) {
			reason := "insufficient_permission:" + spec.RequiredPermission
			warnings = append(warnings, reason)
			rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
				ID:             uuid.New(),
				TenantID:       tc.TenantID,
				ConversationID: conv.ID,
				MessageID:      &userMsg.ID,
				ActorUserID:    actorUserID,
				ToolName:       toolName,
				InputPayload:   args,
				Status:         "denied",
				ErrorReason:    reason,
				DurationMS:     int(time.Since(started).Milliseconds()),
			})
			toolExecs = append(toolExecs, rec)
			s.auditEvent(ctx, tc.TenantID, actorUserID, requestID, "analyst.tool_denied", conv.ID.String(), audit.OutcomeDenied, map[string]any{
				"tool_name":           toolName,
				"required_permission": spec.RequiredPermission,
			})
			continue
		}

		// 4. Schema-validated parameter check (forbid unknown params).
		if errMsg := validateAllowedParams(args, spec.AllowedParams); errMsg != "" {
			rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
				ID:             uuid.New(),
				TenantID:       tc.TenantID,
				ConversationID: conv.ID,
				MessageID:      &userMsg.ID,
				ActorUserID:    actorUserID,
				ToolName:       toolName,
				InputPayload:   args,
				Status:         "validation_error",
				ErrorReason:    errMsg,
				DurationMS:     int(time.Since(started).Milliseconds()),
			})
			toolExecs = append(toolExecs, rec)
			continue
		}

		// 5. Execute deterministic tenant-scoped query.
		res, execErr := s.executeTool(ctx, tc.TenantID, toolName, args)
		if execErr != nil {
			status := "execution_error"
			var valErr *ValidationError
			if errors.As(execErr, &valErr) {
				status = "validation_error"
			}
			rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
				ID:             uuid.New(),
				TenantID:       tc.TenantID,
				ConversationID: conv.ID,
				MessageID:      &userMsg.ID,
				ActorUserID:    actorUserID,
				ToolName:       toolName,
				InputPayload:   args,
				Status:         status,
				ErrorReason:    execErr.Error(),
				DurationMS:     int(time.Since(started).Milliseconds()),
			})
			toolExecs = append(toolExecs, rec)
			continue
		}

		rec, _ := s.repo.RecordToolExecution(ctx, ToolExecution{
			ID:             uuid.New(),
			TenantID:       tc.TenantID,
			ConversationID: conv.ID,
			MessageID:      &userMsg.ID,
			ActorUserID:    actorUserID,
			ToolName:       toolName,
			InputPayload:   args,
			OutputSummary:  res.Data,
			Status:         "succeeded",
			DurationMS:     int(time.Since(started).Milliseconds()),
		})
		toolExecs = append(toolExecs, rec)

		s.auditEvent(ctx, tc.TenantID, actorUserID, requestID, "analyst.tool_executed", conv.ID.String(), audit.OutcomeAllowed, map[string]any{
			"tool_name":          toolName,
			"date_range":         res.DateRange,
			"data_freshness_utc": res.DataFreshnessUTC,
		})

		citations = append(citations, Citation{
			ToolName:         toolName,
			Source:           "cuanih_postgres_deterministic",
			DateRange:        res.DateRange,
			DataFreshnessUTC: res.DataFreshnessUTC,
			Deterministic:    true,
		})
		if res.HasData {
			if tc.Currency != "" && (toolName == "get_cashflow_summary" || toolName == "get_sales_summary") {
				res.Data["currency_code"] = tc.Currency
			}
			groundedFacts[toolName] = res.Data
		}
	}

	answer, provider, modelName, ollamaOK, fallbackReason := s.composeAnswer(ctx, question, groundedFacts, citations, warnings)

	assistantMsg, err := s.repo.CreateMessage(ctx, Message{
		ID:             uuid.New(),
		TenantID:       tc.TenantID,
		ConversationID: conv.ID,
		Role:           "assistant",
		Content:        answer,
		Citations:      citations,
		ModelProvider:  provider,
		ModelName:      modelName,
	})
	if err != nil {
		return AskResponse{}, err
	}

	return AskResponse{
		ConversationID:          conv.ID,
		UserMessage:             userMsg,
		AssistantMessage:        assistantMsg,
		OllamaAvailable:         ollamaOK,
		FallbackReason:          fallbackReason,
		PromptInjectionDetected: false,
		SecurityWarnings:        warnings,
		Citations:               citations,
		ToolExecutions:          toolExecs,
	}, nil
}

func (s *Service) executeTool(ctx context.Context, tenantID uuid.UUID, toolName string, args map[string]any) (ToolMetricResult, error) {
	switch toolName {
	case "get_cashflow_summary":
		start, end, err := parseDateRangeArgs(args)
		if err != nil {
			return ToolMetricResult{}, err
		}
		return s.repo.QueryCashflowSummary(ctx, tenantID, start, end)
	case "get_sales_summary":
		start, end, err := parseDateRangeArgs(args)
		if err != nil {
			return ToolMetricResult{}, err
		}
		return s.repo.QuerySalesSummary(ctx, tenantID, start, end)
	case "get_product_catalog_summary":
		return s.repo.QueryProductCatalogSummary(ctx, tenantID)
	case "get_scenarios_summary":
		return s.repo.QueryScenariosSummary(ctx, tenantID)
	default:
		return ToolMetricResult{}, errors.New("tool_not_allowlisted")
	}
}

func (s *Service) composeAnswer(
	ctx context.Context,
	question string,
	groundedFacts map[string]any,
	citations []Citation,
	warnings []string,
) (answer, provider, modelName string, ollamaOK bool, fallbackReason string) {
	if len(groundedFacts) == 0 {
		if len(warnings) > 0 {
			return fmt.Sprintf("No authorized metrics were returned because tool safety checks denied the request (%s). No numbers were invented.", strings.Join(warnings, ", ")),
				"deterministic_fallback", "", false, "tools_denied"
		}
		if len(citations) > 0 {
			c := citations[0]
			return fmt.Sprintf("No operational records were found for %s (range: %s, freshness: %s). CUANIH does not fabricate metrics when source data is empty.", c.ToolName, c.DateRange, c.DataFreshnessUTC),
				"deterministic_fallback", "", false, "insufficient_data"
		}
		return "Specify an allowlisted read-only tool to inspect verified tenant metrics. CUANIH never invents business numbers.",
			"deterministic_fallback", "", false, "no_tools_requested"
	}

	// Always build deterministic summary first so core intelligence stays available when Ollama is down.
	factKeys := make([]string, 0, len(groundedFacts))
	for k := range groundedFacts {
		factKeys = append(factKeys, k)
	}
	slices.Sort(factKeys)

	parts := make([]string, 0, len(factKeys))
	for _, k := range factKeys {
		raw, _ := json.Marshal(groundedFacts[k])
		parts = append(parts, fmt.Sprintf("%s=%s", k, string(raw)))
	}
	citeParts := make([]string, 0, len(citations))
	for _, c := range citations {
		citeParts = append(citeParts, fmt.Sprintf("%s (range: %s, freshness: %s)", c.ToolName, c.DateRange, c.DataFreshnessUTC))
	}
	deterministicText := fmt.Sprintf("Deterministic backend summary — %s. Sources: %s.", strings.Join(parts, " | "), strings.Join(citeParts, "; "))

	if s.llm == nil || s.llm.ModelName() == "" {
		return deterministicText, "deterministic_fallback", "", false, "ollama_not_configured"
	}

	llmText, err := s.llm.Synthesize(ctx, question, groundedFacts, citations)
	if err != nil {
		return deterministicText, "deterministic_fallback", s.llm.ModelName(), false, "ollama_unavailable"
	}
	return llmText, "ollama", s.llm.ModelName(), true, ""
}

func (s *Service) auditEvent(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action, resourceID string, outcome string, meta map[string]any) {
	if s.auditor == nil {
		return
	}
	tid := tenantID
	if err := s.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "ai_conversation",
		ResourceID:   resourceID,
		Outcome:      outcome,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		s.logger.ErrorContext(ctx, "failed to record analyst audit event",
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}

type Handler struct {
	svc    *Service
	logger *slog.Logger
}

func NewHandler(svc *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

func (h *Handler) HandleListTools(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tools": h.svc.ListTools()})
}

func (h *Handler) HandleListConversations(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context missing")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	limit, offset := parsePagination(r)
	page, err := h.svc.ListConversations(r.Context(), tc.TenantID, id.UserID, limit, offset)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleGetConversation(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context missing")
		return
	}
	convID, err := uuid.Parse(r.PathValue("conversation_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid conversation_id")
		return
	}
	detail, err := h.svc.GetConversationDetail(r.Context(), tc.TenantID, convID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleAsk(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context missing")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	var in AskInput
	if !decodeJSON(w, r, &in) {
		return
	}
	resp, err := h.svc.Ask(r.Context(), tc, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *ValidationError
	switch {
	case errors.As(err, &valErr):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Error(), httpx.ErrorDetail{
			Field:  valErr.Field,
			Reason: valErr.Reason,
		})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "conversation not found")
	default:
		h.logger.ErrorContext(r.Context(), "analyst operation failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "analyst request failed")
	}
}

func detectPromptInjection(question string) []string {
	hits := make([]string, 0)
	for _, p := range promptInjectionPatterns {
		if p.pattern.MatchString(question) {
			hits = append(hits, p.label)
		}
	}
	return hits
}

func checkCrossTenantOverride(args map[string]any, verifiedTenantID string) (string, bool) {
	for _, key := range crossTenantArgKeys {
		raw, exists := args[key]
		if !exists {
			continue
		}
		val := strings.TrimSpace(fmt.Sprintf("%v", raw))
		if val != "" && val != verifiedTenantID {
			return "cross_tenant_scope_violation:" + key, true
		}
	}
	return "", false
}

func validateAllowedParams(args map[string]any, allowed []string) string {
	for key := range args {
		if !slices.Contains(allowed, key) {
			return fmt.Sprintf("unexpected argument %q", key)
		}
	}
	return ""
}

func parseDateRangeArgs(args map[string]any) (string, string, error) {
	start, _ := args["start_date"].(string)
	end, _ := args["end_date"].(string)
	start = strings.TrimSpace(start)
	end = strings.TrimSpace(end)
	if !dateRegex.MatchString(start) || !dateRegex.MatchString(end) {
		return "", "", &ValidationError{Field: "date_range", Reason: "start_date and end_date must be YYYY-MM-DD"}
	}
	if start > end {
		return "", "", &ValidationError{Field: "date_range", Reason: "start_date must be <= end_date"}
	}
	return start, end, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON request body")
		return false
	}
	return true
}

func parsePagination(r *http.Request) (int, int) {
	limit := DefaultPageSize
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			if v > MaxPageSize {
				v = MaxPageSize
			}
			limit = v
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}
	return limit, offset
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilCitations(c []Citation) []Citation {
	if c == nil {
		return []Citation{}
	}
	return c
}
