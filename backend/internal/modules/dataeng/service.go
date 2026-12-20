package dataeng

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
)

// ImportCSVInput holds a CSV import request payload.
type ImportCSVInput struct {
	EntityType string `json:"entity_type"`
	SourceName string `json:"source_name"`
	SourceType string `json:"source_type"`
	CSVContent string `json:"csv_content"`
}

// RegisterDatasetInput holds inputs for evaluating and persisting a versioned dataset snapshot.
type RegisterDatasetInput struct {
	Name            string   `json:"name"`
	Version         string   `json:"version"`
	DatasetKind     string   `json:"dataset_kind"`
	DataOrigin      string   `json:"data_origin"`
	RowCount        int      `json:"row_count"`
	MissingRowCount int      `json:"missing_row_count"`
	DuplicateCount  int      `json:"duplicate_count"`
	ObservedDays    int      `json:"observed_days"`
	MaxDateGapDays  int      `json:"max_date_gap_days"`
	SourceImportIDs []string `json:"source_import_ids"`
	SchemaVersion   string   `json:"schema_version"`
}

// Service implements Phase 5 idempotent CSV imports, row-level validation, and dataset quality gates.
type Service struct {
	repo    Repository
	auditor audit.Writer
	logger  *slog.Logger
}

// NewService creates a data engineering Service.
func NewService(repo Repository, auditor audit.Writer, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{repo: repo, auditor: auditor, logger: logger}
}

// ImportCSV executes an idempotent, row-validated CSV import for the active tenant.
func (s *Service) ImportCSV(
	ctx context.Context,
	tenantID uuid.UUID,
	actorUserID, requestID, idempotencyKey string,
	in ImportCSVInput,
) (DataImport, []ImportRowError, bool, error) {
	entityType := strings.TrimSpace(in.EntityType)
	switch entityType {
	case "products", "sales", "purchases", "financial_transactions":
	default:
		return DataImport{}, nil, false, &ValidationError{
			Field:  "entity_type",
			Reason: "must be products, sales, purchases, or financial_transactions",
		}
	}

	sourceName := strings.TrimSpace(in.SourceName)
	if sourceName == "" {
		return DataImport{}, nil, false, &ValidationError{Field: "source_name", Reason: "is required"}
	}

	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = "import"
	}
	switch sourceType {
	case "import", "demo", "synthetic", "integration":
	default:
		return DataImport{}, nil, false, &ValidationError{Field: "source_type", Reason: "must be import, demo, synthetic, or integration"}
	}

	_, contentHash := NormalizeAndHashCSV(in.CSVContent)
	existing, err := s.repo.FindImportByHashOrKey(ctx, tenantID, entityType, contentHash, idempotencyKey)
	if err != nil {
		return DataImport{}, nil, false, err
	}
	if existing != nil {
		existing.Replayed = true
		rowErrs, _, err := s.repo.ListImportRowErrors(ctx, tenantID, existing.ID, MaxPageSize, 0)
		if err != nil {
			return DataImport{}, nil, false, err
		}
		return *existing, rowErrs, true, nil
	}

	importID := uuid.New()
	valRes, err := ValidateCSV(tenantID, importID, entityType, in.CSVContent)
	if err != nil {
		return DataImport{}, nil, false, err
	}

	status := "completed"
	if valRes.ValidRows == 0 {
		status = "failed"
	} else if valRes.ErrorRows > 0 {
		status = "completed_with_errors"
	}

	var idemPtr *string
	if idempotencyKey != "" {
		k := idempotencyKey
		idemPtr = &k
	}

	created, err := s.repo.CreateImportWithErrors(ctx, DataImport{
		ID:                importID,
		TenantID:          tenantID,
		EntityType:        entityType,
		SourceName:        sourceName,
		SourceType:        sourceType,
		ContentSHA256:     valRes.ContentSHA256,
		IdempotencyKey:    idemPtr,
		Status:            status,
		TotalRows:         valRes.TotalRows,
		ValidRows:         valRes.ValidRows,
		ErrorRows:         valRes.ErrorRows,
		ValidationSummary: valRes.SummaryMetadata,
		ImportedBy:        actorUserID,
	}, valRes.Errors)
	if err != nil {
		return DataImport{}, nil, false, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "dataeng.csv_imported", "data_import", created.ID.String(), map[string]any{
		"entity_type": created.EntityType,
		"source_type": created.SourceType,
		"status":      created.Status,
		"valid_rows":  created.ValidRows,
		"error_rows":  created.ErrorRows,
	})
	return created, valRes.Errors, false, nil
}

func (s *Service) ListImports(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[DataImport], error) {
	items, total, err := s.repo.ListImports(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[DataImport]{}, err
	}
	return Page[DataImport]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func (s *Service) ListImportRowErrors(ctx context.Context, tenantID, importID uuid.UUID, limit, offset int) (Page[ImportRowError], error) {
	if _, err := s.repo.GetImport(ctx, tenantID, importID); err != nil {
		return Page[ImportRowError]{}, err
	}
	items, total, err := s.repo.ListImportRowErrors(ctx, tenantID, importID, limit, offset)
	if err != nil {
		return Page[ImportRowError]{}, err
	}
	return Page[ImportRowError]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// RegisterDataset evaluates deterministic data-quality gates before marking a dataset eligible for modeling.
func (s *Service) RegisterDataset(
	ctx context.Context,
	tenantID uuid.UUID,
	actorUserID, requestID string,
	in RegisterDatasetInput,
) (Dataset, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Dataset{}, &ValidationError{Field: "name", Reason: "is required"}
	}
	version := strings.TrimSpace(in.Version)
	if version == "" {
		return Dataset{}, &ValidationError{Field: "version", Reason: "is required"}
	}
	kind := strings.TrimSpace(in.DatasetKind)
	switch kind {
	case "commerce_demand", "finance_cashflow", "inventory_stock", "general":
	default:
		return Dataset{}, &ValidationError{Field: "dataset_kind", Reason: "must be commerce_demand, finance_cashflow, inventory_stock, or general"}
	}
	origin := strings.TrimSpace(in.DataOrigin)
	switch origin {
	case "production", "imported", "demo", "synthetic":
	default:
		return Dataset{}, &ValidationError{Field: "data_origin", Reason: "must be production, imported, demo, or synthetic"}
	}
	if in.RowCount < 0 || in.MissingRowCount < 0 || in.DuplicateCount < 0 || in.ObservedDays < 0 || in.MaxDateGapDays < 0 {
		return Dataset{}, &ValidationError{Field: "row_count", Reason: "quality counts must be non-negative"}
	}

	reasons := make([]string, 0)
	missingRatio := 0.0
	dupRatio := 0.0
	if in.RowCount == 0 {
		reasons = append(reasons, "dataset has zero rows")
	} else {
		missingRatio = float64(in.MissingRowCount) / float64(in.RowCount)
		dupRatio = float64(in.DuplicateCount) / float64(in.RowCount)
	}
	if missingRatio > 0.05 {
		reasons = append(reasons, "missing_ratio exceeds 5% threshold")
	}
	if dupRatio > 0.02 {
		reasons = append(reasons, "duplicate_ratio exceeds 2% threshold")
	}
	if in.ObservedDays < 14 {
		reasons = append(reasons, "observed_days below 14-day minimum history sufficiency gate")
	}
	if in.MaxDateGapDays > 7 {
		reasons = append(reasons, "max_date_gap_days exceeds 7-day continuity threshold")
	}

	isNonProduction := origin == "demo" || origin == "synthetic"
	status := "eligible"
	if len(reasons) > 0 {
		status = "rejected"
	}

	schemaVersion := strings.TrimSpace(in.SchemaVersion)
	if schemaVersion == "" {
		schemaVersion = "v1"
	}
	importIDs := in.SourceImportIDs
	if importIDs == nil {
		importIDs = []string{}
	}

	created, err := s.repo.CreateDataset(ctx, Dataset{
		ID:          uuid.New(),
		TenantID:    tenantID,
		Name:        name,
		Version:     version,
		DatasetKind: kind,
		DataOrigin:  origin,
		Status:      status,
		RowCount:    in.RowCount,
		Provenance: map[string]any{
			"source_import_ids": importIDs,
			"schema_version":    schemaVersion,
			"data_origin":       origin,
		},
		QualityReport: map[string]any{
			"missing_ratio":             missingRatio,
			"duplicate_ratio":           dupRatio,
			"observed_days":             in.ObservedDays,
			"max_date_gap_days":         in.MaxDateGapDays,
			"is_demo_or_synthetic":      isNonProduction,
			"production_model_eligible": status == "eligible" && !isNonProduction,
			"failed_gates":              reasons,
		},
		CreatedBy: actorUserID,
	})
	if err != nil {
		return Dataset{}, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "dataeng.dataset_registered", "dataset", created.ID.String(), map[string]any{
		"name":        created.Name,
		"version":     created.Version,
		"data_origin": created.DataOrigin,
		"status":      created.Status,
	})
	return created, nil
}

func (s *Service) ListDatasets(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Dataset], error) {
	items, total, err := s.repo.ListDatasets(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Dataset]{}, err
	}
	return Page[Dataset]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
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
		s.logger.ErrorContext(ctx, "failed to record dataeng audit event",
			slog.String("request_id", requestID),
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}
