package dataeng

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	MaxCSVRows      = 5000
	MaxDecimalScale = 4
)

var (
	ErrNotFound = errors.New("data engineering resource not found")
	ErrConflict = errors.New("data engineering resource conflict")
)

// ValidationError carries field-level validation failure details.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Reason)
}

// Page wraps paginated responses.
type Page[T any] struct {
	Items  []T `json:"items"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

// DataImport represents one tracked import batch with provenance and summary counts.
type DataImport struct {
	ID                uuid.UUID      `json:"id"`
	TenantID          uuid.UUID      `json:"tenant_id"`
	EntityType        string         `json:"entity_type"`
	SourceName        string         `json:"source_name"`
	SourceType        string         `json:"source_type"`
	ContentSHA256     string         `json:"content_sha256"`
	IdempotencyKey    *string        `json:"idempotency_key,omitempty"`
	Status            string         `json:"status"`
	TotalRows         int            `json:"total_rows"`
	ValidRows         int            `json:"valid_rows"`
	ErrorRows         int            `json:"error_rows"`
	ValidationSummary map[string]any `json:"validation_summary"`
	ImportedBy        string         `json:"imported_by"`
	ImportedAt        time.Time      `json:"imported_at"`
	Replayed          bool           `json:"replayed"`
}

// ImportRowError describes one row-level validation failure within an import batch.
type ImportRowError struct {
	ID         uuid.UUID      `json:"id"`
	TenantID   uuid.UUID      `json:"tenant_id"`
	ImportID   uuid.UUID      `json:"import_id"`
	RowNumber  int            `json:"row_number"`
	ErrorCode  string         `json:"error_code"`
	FieldName  string         `json:"field_name"`
	Message    string         `json:"message"`
	RawExcerpt map[string]any `json:"raw_excerpt"`
	CreatedAt  time.Time      `json:"created_at"`
}

// Dataset represents a versioned, quality-gated dataset snapshot ready (or rejected) for modeling.
type Dataset struct {
	ID            uuid.UUID      `json:"id"`
	TenantID      uuid.UUID      `json:"tenant_id"`
	Name          string         `json:"name"`
	Version       string         `json:"version"`
	DatasetKind   string         `json:"dataset_kind"`
	DataOrigin    string         `json:"data_origin"`
	Status        string         `json:"status"`
	RowCount      int            `json:"row_count"`
	Provenance    map[string]any `json:"provenance"`
	QualityReport map[string]any `json:"quality_report"`
	CreatedBy     string         `json:"created_by"`
	CreatedAt     time.Time      `json:"created_at"`
}
