package decisions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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
	ErrNotFound           = errors.New("scenario not found")
	ErrInfeasibleApproval = errors.New("cannot approve an infeasible scenario")
)

type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Reason)
}

type ScenarioResult struct {
	ID                         uuid.UUID      `json:"id"`
	ScenarioID                 uuid.UUID      `json:"scenario_id"`
	Status                     string         `json:"status"`
	Summary                    map[string]any `json:"summary"`
	Recommendations            []any          `json:"recommendations"`
	InfeasibilityReasons       []string       `json:"infeasibility_reasons"`
	AutonomousExecutionBlocked bool           `json:"autonomous_execution_blocked"`
	CreatedAt                  time.Time      `json:"created_at"`
}

type Scenario struct {
	ID             uuid.UUID       `json:"id"`
	TenantID       uuid.UUID       `json:"tenant_id"`
	Name           string          `json:"name"`
	ScenarioType   string          `json:"scenario_type"`
	Objective      string          `json:"objective"`
	Assumptions    map[string]any  `json:"assumptions"`
	Constraints    map[string]any  `json:"constraints"`
	ApprovalStatus string          `json:"approval_status"`
	ApprovedBy     *string         `json:"approved_by"`
	ApprovedAt     *time.Time      `json:"approved_at"`
	ApprovalNote   string          `json:"approval_note"`
	CreatedBy      string          `json:"created_by"`
	LatestResult   *ScenarioResult `json:"latest_result,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Page[T any] struct {
	Items  []T `json:"items"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

type CreateScenarioInput struct {
	Name                 string         `json:"name"`
	ScenarioType         string         `json:"scenario_type"`
	Objective            string         `json:"objective"`
	Assumptions          map[string]any `json:"assumptions"`
	Constraints          map[string]any `json:"constraints"`
	ResultStatus         string         `json:"result_status"`
	Summary              map[string]any `json:"summary"`
	Recommendations      []any          `json:"recommendations"`
	InfeasibilityReasons []string       `json:"infeasibility_reasons"`
}

type ApprovalDecisionInput struct {
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

type Repository interface {
	CreateScenarioWithResult(ctx context.Context, sc Scenario, res ScenarioResult) (Scenario, error)
	GetScenario(ctx context.Context, tenantID, scenarioID uuid.UUID) (Scenario, error)
	ListScenarios(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Scenario, int, error)
	RecordApproval(ctx context.Context, tenantID, scenarioID uuid.UUID, decision, approverID, note string, approvedAt time.Time) (Scenario, error)
}

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) CreateScenarioWithResult(ctx context.Context, sc Scenario, res ScenarioResult) (Scenario, error) {
	assumpJSON, _ := json.Marshal(nonNilMap(sc.Assumptions))
	constrJSON, _ := json.Marshal(nonNilMap(sc.Constraints))
	sumJSON, _ := json.Marshal(nonNilMap(res.Summary))
	recJSON, _ := json.Marshal(nonNilSlice(res.Recommendations))
	infJSON, _ := json.Marshal(nonNilStrings(res.InfeasibilityReasons))

	err := database.WithTenantTx(ctx, r.pool, sc.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const scQ = `
			INSERT INTO scenarios (id, tenant_id, name, scenario_type, objective, assumptions, constraints, approval_status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, 'pending_approval', $8)
			RETURNING created_at, updated_at
		`
		if err := tx.QueryRow(ctx, scQ,
			sc.ID, sc.TenantID, sc.Name, sc.ScenarioType, sc.Objective, assumpJSON, constrJSON, sc.CreatedBy,
		).Scan(&sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return fmt.Errorf("inserting scenario: %w", err)
		}

		const resQ = `
			INSERT INTO scenario_results (id, tenant_id, scenario_id, status, summary, recommendations, infeasibility_reasons, autonomous_execution_blocked)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb, TRUE)
			RETURNING created_at
		`
		if err := tx.QueryRow(ctx, resQ,
			res.ID, sc.TenantID, sc.ID, res.Status, sumJSON, recJSON, infJSON,
		).Scan(&res.CreatedAt); err != nil {
			return fmt.Errorf("inserting scenario_result: %w", err)
		}
		return nil
	})
	if err != nil {
		return Scenario{}, err
	}
	res.AutonomousExecutionBlocked = true
	sc.ApprovalStatus = "pending_approval"
	sc.LatestResult = &res
	return sc, nil
}

func (r *PostgresRepository) GetScenario(ctx context.Context, tenantID, scenarioID uuid.UUID) (Scenario, error) {
	const q = `
		SELECT id, tenant_id, name, scenario_type, objective, assumptions, constraints,
		       approval_status, approved_by, approved_at, approval_note, created_by, created_at, updated_at
		FROM scenarios
		WHERE tenant_id = $1 AND id = $2
	`
	var (
		sc        Scenario
		assumpRaw []byte
		constrRaw []byte
	)
	err := r.pool.QueryRow(ctx, q, tenantID, scenarioID).Scan(
		&sc.ID, &sc.TenantID, &sc.Name, &sc.ScenarioType, &sc.Objective, &assumpRaw, &constrRaw,
		&sc.ApprovalStatus, &sc.ApprovedBy, &sc.ApprovedAt, &sc.ApprovalNote, &sc.CreatedBy, &sc.CreatedAt, &sc.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Scenario{}, ErrNotFound
		}
		return Scenario{}, fmt.Errorf("querying scenario: %w", err)
	}
	_ = json.Unmarshal(assumpRaw, &sc.Assumptions)
	_ = json.Unmarshal(constrRaw, &sc.Constraints)

	res, err := r.loadLatestResult(ctx, tenantID, sc.ID)
	if err != nil {
		return Scenario{}, err
	}
	sc.LatestResult = res
	return sc, nil
}

func (r *PostgresRepository) loadLatestResult(ctx context.Context, tenantID, scenarioID uuid.UUID) (*ScenarioResult, error) {
	const q = `
		SELECT id, scenario_id, status, summary, recommendations, infeasibility_reasons, autonomous_execution_blocked, created_at
		FROM scenario_results
		WHERE tenant_id = $1 AND scenario_id = $2
		ORDER BY created_at DESC, id DESC
		LIMIT 1
	`
	var (
		res    ScenarioResult
		sumRaw []byte
		recRaw []byte
		infRaw []byte
	)
	err := r.pool.QueryRow(ctx, q, tenantID, scenarioID).Scan(
		&res.ID, &res.ScenarioID, &res.Status, &sumRaw, &recRaw, &infRaw, &res.AutonomousExecutionBlocked, &res.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("loading scenario result: %w", err)
	}
	_ = json.Unmarshal(sumRaw, &res.Summary)
	_ = json.Unmarshal(recRaw, &res.Recommendations)
	_ = json.Unmarshal(infRaw, &res.InfeasibilityReasons)
	return &res, nil
}

func (r *PostgresRepository) ListScenarios(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Scenario, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM scenarios WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting scenarios: %w", err)
	}
	const q = `
		SELECT id, tenant_id, name, scenario_type, objective, assumptions, constraints,
		       approval_status, approved_by, approved_at, approval_note, created_by, created_at, updated_at
		FROM scenarios
		WHERE tenant_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing scenarios: %w", err)
	}
	defer rows.Close()

	items := make([]Scenario, 0)
	for rows.Next() {
		var (
			sc        Scenario
			assumpRaw []byte
			constrRaw []byte
		)
		if err := rows.Scan(
			&sc.ID, &sc.TenantID, &sc.Name, &sc.ScenarioType, &sc.Objective, &assumpRaw, &constrRaw,
			&sc.ApprovalStatus, &sc.ApprovedBy, &sc.ApprovedAt, &sc.ApprovalNote, &sc.CreatedBy, &sc.CreatedAt, &sc.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning scenario: %w", err)
		}
		_ = json.Unmarshal(assumpRaw, &sc.Assumptions)
		_ = json.Unmarshal(constrRaw, &sc.Constraints)
		items = append(items, sc)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating scenarios: %w", err)
	}
	for i := range items {
		res, err := r.loadLatestResult(ctx, tenantID, items[i].ID)
		if err != nil {
			return nil, 0, err
		}
		items[i].LatestResult = res
	}
	return items, total, nil
}

func (r *PostgresRepository) RecordApproval(ctx context.Context, tenantID, scenarioID uuid.UUID, decision, approverID, note string, approvedAt time.Time) (Scenario, error) {
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			UPDATE scenarios
			SET approval_status = $3, approved_by = $4, approved_at = $5, approval_note = $6, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`
		tag, err := tx.Exec(ctx, q, tenantID, scenarioID, decision, approverID, approvedAt, note)
		if err != nil {
			return fmt.Errorf("recording scenario decision: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return Scenario{}, err
	}
	return r.GetScenario(ctx, tenantID, scenarioID)
}

type Service struct {
	repo    Repository
	auditor audit.Writer
	logger  *slog.Logger
	now     func() time.Time
}

func NewService(repo Repository, auditor audit.Writer, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{repo: repo, auditor: auditor, logger: logger, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) CreateScenario(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID string, in CreateScenarioInput) (Scenario, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Scenario{}, &ValidationError{Field: "name", Reason: "is required"}
	}
	stype := strings.TrimSpace(in.ScenarioType)
	switch stype {
	case "pricing_margin", "cashflow_stress", "restock_optimization", "custom":
	default:
		return Scenario{}, &ValidationError{Field: "scenario_type", Reason: "must be pricing_margin, cashflow_stress, restock_optimization, or custom"}
	}
	obj := strings.TrimSpace(in.Objective)
	if obj == "" {
		return Scenario{}, &ValidationError{Field: "objective", Reason: "is required"}
	}
	resStatus := strings.TrimSpace(in.ResultStatus)
	if resStatus != "feasible" && resStatus != "infeasible" {
		return Scenario{}, &ValidationError{Field: "result_status", Reason: "must be 'feasible' or 'infeasible'"}
	}
	if resStatus == "infeasible" && len(in.InfeasibilityReasons) == 0 {
		return Scenario{}, &ValidationError{Field: "infeasibility_reasons", Reason: "must disclose at least one reason for infeasible scenarios"}
	}

	scID := uuid.New()
	created, err := s.repo.CreateScenarioWithResult(ctx, Scenario{
		ID:             scID,
		TenantID:       tenantID,
		Name:           name,
		ScenarioType:   stype,
		Objective:      obj,
		Assumptions:    nonNilMap(in.Assumptions),
		Constraints:    nonNilMap(in.Constraints),
		ApprovalStatus: "pending_approval",
		CreatedBy:      actorUserID,
	}, ScenarioResult{
		ID:                         uuid.New(),
		ScenarioID:                 scID,
		Status:                     resStatus,
		Summary:                    nonNilMap(in.Summary),
		Recommendations:            nonNilSlice(in.Recommendations),
		InfeasibilityReasons:       nonNilStrings(in.InfeasibilityReasons),
		AutonomousExecutionBlocked: true,
	})
	if err != nil {
		return Scenario{}, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "decisions.scenario_created", "scenario", created.ID.String(), map[string]any{
		"scenario_type": created.ScenarioType,
		"result_status": resStatus,
	})
	return created, nil
}

func (s *Service) ListScenarios(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Scenario], error) {
	items, total, err := s.repo.ListScenarios(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Scenario]{}, err
	}
	return Page[Scenario]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// DecideScenario enforces explicit human approval and blocks approving infeasible scenarios (FR-041).
func (s *Service) DecideScenario(ctx context.Context, tenantID, scenarioID uuid.UUID, approverID, requestID string, in ApprovalDecisionInput) (Scenario, error) {
	decision := strings.TrimSpace(in.Decision)
	if decision != "approved" && decision != "rejected" {
		return Scenario{}, &ValidationError{Field: "decision", Reason: "must be 'approved' or 'rejected'"}
	}

	sc, err := s.repo.GetScenario(ctx, tenantID, scenarioID)
	if err != nil {
		return Scenario{}, err
	}
	if decision == "approved" && (sc.LatestResult == nil || sc.LatestResult.Status != "feasible") {
		return Scenario{}, ErrInfeasibleApproval
	}

	updated, err := s.repo.RecordApproval(ctx, tenantID, scenarioID, decision, approverID, strings.TrimSpace(in.Note), s.now().UTC())
	if err != nil {
		return Scenario{}, err
	}

	s.auditAction(ctx, tenantID, approverID, requestID, "decisions.scenario_"+decision, "scenario", updated.ID.String(), map[string]any{
		"decision": decision,
	})
	return updated, nil
}

func (s *Service) auditAction(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action, resourceType, resourceID string, meta map[string]any) {
	if s.auditor == nil {
		return
	}
	tid := tenantID
	if err := s.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Outcome:      audit.OutcomeAllowed,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		s.logger.ErrorContext(ctx, "failed to record decision audit event",
			slog.String("request_id", requestID),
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

func (h *Handler) HandleCreateScenario(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	var in CreateScenarioInput
	if !decodeJSON(w, r, &in) {
		return
	}
	created, err := h.svc.CreateScenario(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) HandleListScenarios(w http.ResponseWriter, r *http.Request) {
	tc, _, ok := requireContext(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parsePagination(w, r)
	if !ok {
		return
	}
	page, err := h.svc.ListScenarios(r.Context(), tc.TenantID, limit, offset)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (h *Handler) HandleDecideScenario(w http.ResponseWriter, r *http.Request) {
	tc, id, ok := requireContext(w, r)
	if !ok {
		return
	}
	scenarioID, err := uuid.Parse(r.PathValue("scenario_id"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid scenario_id format")
		return
	}
	var in ApprovalDecisionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	updated, err := h.svc.DecideScenario(r.Context(), tc.TenantID, scenarioID, id.UserID, httpx.RequestIDFromContext(r.Context()), in)
	if err != nil {
		h.writeDomainError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func requireContext(w http.ResponseWriter, r *http.Request) (tenancy.TenantContext, auth.Identity, bool) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return tenancy.TenantContext{}, auth.Identity{}, false
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return tenancy.TenantContext{}, auth.Identity{}, false
	}
	return tc, id, true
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

func parsePagination(w http.ResponseWriter, r *http.Request) (int, int, bool) {
	limit := DefaultPageSize
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > MaxPageSize {
			httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid pagination parameter")
			return 0, 0, false
		}
		limit = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid pagination parameter")
			return 0, 0, false
		}
		offset = v
	}
	return limit, offset, true
}

func (h *Handler) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request validation failed", httpx.ErrorDetail{
			Field:  valErr.Field,
			Reason: valErr.Reason,
		})
		return
	}
	switch {
	case errors.Is(err, ErrInfeasibleApproval):
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "infeasible scenarios cannot be approved")
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "scenario not found")
	default:
		h.logger.ErrorContext(r.Context(), "decision request failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to process scenario request")
	}
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilSlice(s []any) []any {
	if s == nil {
		return []any{}
	}
	return s
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
