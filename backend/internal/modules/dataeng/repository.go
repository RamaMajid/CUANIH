package dataeng

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

// Repository defines tenant-scoped persistence operations for imports, row errors, and versioned datasets.
type Repository interface {
	FindImportByHashOrKey(ctx context.Context, tenantID uuid.UUID, entityType, contentSHA256, idempotencyKey string) (*DataImport, error)
	CreateImportWithErrors(ctx context.Context, imp DataImport, rowErrors []ImportRowError) (DataImport, error)
	ListImports(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]DataImport, int, error)
	GetImport(ctx context.Context, tenantID, importID uuid.UUID) (DataImport, error)
	ListImportRowErrors(ctx context.Context, tenantID, importID uuid.UUID, limit, offset int) ([]ImportRowError, int, error)

	CreateDataset(ctx context.Context, ds Dataset) (Dataset, error)
	ListDatasets(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Dataset, int, error)
}

// PostgresRepository implements Repository against PostgreSQL with parameterized queries and RLS-scoped transactions.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a PostgreSQL-backed data engineering repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func mapPGError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: %s", ErrConflict, pgErr.ConstraintName)
	}
	return err
}

func (r *PostgresRepository) FindImportByHashOrKey(ctx context.Context, tenantID uuid.UUID, entityType, contentSHA256, idempotencyKey string) (*DataImport, error) {
	const q = `
		SELECT id, tenant_id, entity_type, source_name, source_type, content_sha256, idempotency_key,
		       status, total_rows, valid_rows, error_rows, validation_summary, imported_by, imported_at
		FROM data_imports
		WHERE tenant_id = $1
		  AND (
		      (entity_type = $2 AND content_sha256 = $3)
		      OR ($4 <> '' AND idempotency_key = $4)
		  )
		LIMIT 1
	`
	var result *DataImport
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var (
			imp        DataImport
			summaryRaw []byte
		)
		scanErr := tx.QueryRow(ctx, q, tenantID, entityType, contentSHA256, idempotencyKey).Scan(
			&imp.ID, &imp.TenantID, &imp.EntityType, &imp.SourceName, &imp.SourceType, &imp.ContentSHA256,
			&imp.IdempotencyKey, &imp.Status, &imp.TotalRows, &imp.ValidRows, &imp.ErrorRows,
			&summaryRaw, &imp.ImportedBy, &imp.ImportedAt,
		)
		if scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("looking up existing import: %w", scanErr)
		}
		if len(summaryRaw) > 0 {
			_ = json.Unmarshal(summaryRaw, &imp.ValidationSummary)
		}
		result = &imp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *PostgresRepository) CreateImportWithErrors(ctx context.Context, imp DataImport, rowErrors []ImportRowError) (DataImport, error) {
	summaryJSON, err := json.Marshal(imp.ValidationSummary)
	if err != nil {
		return DataImport{}, fmt.Errorf("encoding validation summary: %w", err)
	}

	const impQ = `
		INSERT INTO data_imports (
			id, tenant_id, entity_type, source_name, source_type, content_sha256, idempotency_key,
			status, total_rows, valid_rows, error_rows, validation_summary, imported_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13)
		RETURNING imported_at
	`
	const errQ = `
		INSERT INTO import_row_errors (id, tenant_id, import_id, row_number, error_code, field_name, message, raw_excerpt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb)
	`

	err = database.WithTenantTx(ctx, r.pool, imp.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, impQ,
			imp.ID, imp.TenantID, imp.EntityType, imp.SourceName, imp.SourceType, imp.ContentSHA256,
			imp.IdempotencyKey, imp.Status, imp.TotalRows, imp.ValidRows, imp.ErrorRows, summaryJSON, imp.ImportedBy,
		).Scan(&imp.ImportedAt); err != nil {
			return fmt.Errorf("inserting data_import: %w", mapPGError(err))
		}

		for _, rowErr := range rowErrors {
			excerptJSON, mErr := json.Marshal(rowErr.RawExcerpt)
			if mErr != nil {
				excerptJSON = []byte("{}")
			}
			if _, err := tx.Exec(ctx, errQ,
				rowErr.ID, imp.TenantID, imp.ID, rowErr.RowNumber, rowErr.ErrorCode, rowErr.FieldName, rowErr.Message, excerptJSON,
			); err != nil {
				return fmt.Errorf("inserting import_row_error: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return DataImport{}, err
	}
	return imp, nil
}

func (r *PostgresRepository) GetImport(ctx context.Context, tenantID, importID uuid.UUID) (DataImport, error) {
	const q = `
		SELECT id, tenant_id, entity_type, source_name, source_type, content_sha256, idempotency_key,
		       status, total_rows, valid_rows, error_rows, validation_summary, imported_by, imported_at
		FROM data_imports
		WHERE tenant_id = $1 AND id = $2
	`
	var imp DataImport
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var summaryRaw []byte
		scanErr := tx.QueryRow(ctx, q, tenantID, importID).Scan(
			&imp.ID, &imp.TenantID, &imp.EntityType, &imp.SourceName, &imp.SourceType, &imp.ContentSHA256,
			&imp.IdempotencyKey, &imp.Status, &imp.TotalRows, &imp.ValidRows, &imp.ErrorRows,
			&summaryRaw, &imp.ImportedBy, &imp.ImportedAt,
		)
		if scanErr != nil {
			if errors.Is(scanErr, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("querying data_import: %w", scanErr)
		}
		if len(summaryRaw) > 0 {
			_ = json.Unmarshal(summaryRaw, &imp.ValidationSummary)
		}
		return nil
	})
	if err != nil {
		return DataImport{}, err
	}
	return imp, nil
}

func (r *PostgresRepository) ListImports(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]DataImport, int, error) {
	var (
		total int
		items = make([]DataImport, 0)
	)
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM data_imports WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
			return fmt.Errorf("counting data imports: %w", err)
		}
		const q = `
			SELECT id, tenant_id, entity_type, source_name, source_type, content_sha256, idempotency_key,
			       status, total_rows, valid_rows, error_rows, validation_summary, imported_by, imported_at
			FROM data_imports
			WHERE tenant_id = $1
			ORDER BY imported_at DESC, id DESC
			LIMIT $2 OFFSET $3
		`
		rows, err := tx.Query(ctx, q, tenantID, limit, offset)
		if err != nil {
			return fmt.Errorf("listing data imports: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var (
				imp        DataImport
				summaryRaw []byte
			)
			if err := rows.Scan(
				&imp.ID, &imp.TenantID, &imp.EntityType, &imp.SourceName, &imp.SourceType, &imp.ContentSHA256,
				&imp.IdempotencyKey, &imp.Status, &imp.TotalRows, &imp.ValidRows, &imp.ErrorRows,
				&summaryRaw, &imp.ImportedBy, &imp.ImportedAt,
			); err != nil {
				return fmt.Errorf("scanning data_import: %w", err)
			}
			if len(summaryRaw) > 0 {
				_ = json.Unmarshal(summaryRaw, &imp.ValidationSummary)
			}
			items = append(items, imp)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating data imports: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *PostgresRepository) ListImportRowErrors(ctx context.Context, tenantID, importID uuid.UUID, limit, offset int) ([]ImportRowError, int, error) {
	var (
		total int
		items = make([]ImportRowError, 0)
	)
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			"SELECT count(*) FROM import_row_errors WHERE tenant_id = $1 AND import_id = $2",
			tenantID, importID,
		).Scan(&total); err != nil {
			return fmt.Errorf("counting import row errors: %w", err)
		}
		const q = `
			SELECT id, tenant_id, import_id, row_number, error_code, field_name, message, raw_excerpt, created_at
			FROM import_row_errors
			WHERE tenant_id = $1 AND import_id = $2
			ORDER BY row_number ASC, id ASC
			LIMIT $3 OFFSET $4
		`
		rows, err := tx.Query(ctx, q, tenantID, importID, limit, offset)
		if err != nil {
			return fmt.Errorf("listing import row errors: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var (
				re         ImportRowError
				excerptRaw []byte
			)
			if err := rows.Scan(
				&re.ID, &re.TenantID, &re.ImportID, &re.RowNumber, &re.ErrorCode,
				&re.FieldName, &re.Message, &excerptRaw, &re.CreatedAt,
			); err != nil {
				return fmt.Errorf("scanning import row error: %w", err)
			}
			if len(excerptRaw) > 0 {
				_ = json.Unmarshal(excerptRaw, &re.RawExcerpt)
			}
			items = append(items, re)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating import row errors: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *PostgresRepository) CreateDataset(ctx context.Context, ds Dataset) (Dataset, error) {
	provJSON, err := json.Marshal(ds.Provenance)
	if err != nil {
		return Dataset{}, fmt.Errorf("encoding dataset provenance: %w", err)
	}
	qualJSON, err := json.Marshal(ds.QualityReport)
	if err != nil {
		return Dataset{}, fmt.Errorf("encoding dataset quality report: %w", err)
	}
	const q = `
		INSERT INTO datasets (id, tenant_id, name, version, dataset_kind, data_origin, status, row_count, provenance, quality_report, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11)
		RETURNING created_at
	`
	err = database.WithTenantTx(ctx, r.pool, ds.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, q,
			ds.ID, ds.TenantID, ds.Name, ds.Version, ds.DatasetKind, ds.DataOrigin,
			ds.Status, ds.RowCount, provJSON, qualJSON, ds.CreatedBy,
		).Scan(&ds.CreatedAt); err != nil {
			return fmt.Errorf("creating dataset: %w", mapPGError(err))
		}
		return nil
	})
	if err != nil {
		return Dataset{}, err
	}
	return ds, nil
}

func (r *PostgresRepository) ListDatasets(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Dataset, int, error) {
	var (
		total int
		items = make([]Dataset, 0)
	)
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM datasets WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
			return fmt.Errorf("counting datasets: %w", err)
		}
		const q = `
			SELECT id, tenant_id, name, version, dataset_kind, data_origin, status, row_count, provenance, quality_report, created_by, created_at
			FROM datasets
			WHERE tenant_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2 OFFSET $3
		`
		rows, err := tx.Query(ctx, q, tenantID, limit, offset)
		if err != nil {
			return fmt.Errorf("listing datasets: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var (
				ds      Dataset
				provRaw []byte
				qualRaw []byte
			)
			if err := rows.Scan(
				&ds.ID, &ds.TenantID, &ds.Name, &ds.Version, &ds.DatasetKind, &ds.DataOrigin,
				&ds.Status, &ds.RowCount, &provRaw, &qualRaw, &ds.CreatedBy, &ds.CreatedAt,
			); err != nil {
				return fmt.Errorf("scanning dataset: %w", err)
			}
			if len(provRaw) > 0 {
				_ = json.Unmarshal(provRaw, &ds.Provenance)
			}
			if len(qualRaw) > 0 {
				_ = json.Unmarshal(qualRaw, &ds.QualityReport)
			}
			items = append(items, ds)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating datasets: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}
