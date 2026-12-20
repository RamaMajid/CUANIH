package backup

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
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
	// CurrentSchemaVersion identifies the tenant JSON backup snapshot contract.
	CurrentSchemaVersion = "1.0"
	maxRestoreBodyBytes  = 5 << 20 // 5 MiB bounded upload
)

// ProductRecord is a portable product/service record inside a tenant backup snapshot.
type ProductRecord struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Category      string    `json:"category"`
	SKU           *string   `json:"sku,omitempty"`
	UnitOfMeasure string    `json:"unit_of_measure"`
	DefaultPrice  string    `json:"default_price"`
	Status        string    `json:"status"`
}

// PartyRecord is a portable customer or supplier record inside a tenant backup snapshot.
type PartyRecord struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	ContactInfo string    `json:"contact_info"`
	Status      string    `json:"status"`
}

// FinanceAccountRecord is a portable financial account record.
type FinanceAccountRecord struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	AccountType    string    `json:"account_type"`
	CurrencyCode   string    `json:"currency_code"`
	OpeningBalance string    `json:"opening_balance"`
	Status         string    `json:"status"`
}

// FinanceCategoryRecord is a portable financial category record.
type FinanceCategoryRecord struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	CategoryType string    `json:"category_type"`
	Status       string    `json:"status"`
}

// FinanceTransactionRecord is a portable immutable financial ledger entry.
type FinanceTransactionRecord struct {
	ID             uuid.UUID `json:"id"`
	AccountID      uuid.UUID `json:"account_id"`
	CategoryID     uuid.UUID `json:"category_id"`
	Direction      string    `json:"direction"`
	Amount         string    `json:"amount"`
	CurrencyCode   string    `json:"currency_code"`
	OccurredAt     time.Time `json:"occurred_at"`
	SourceType     string    `json:"source_type"`
	ReferenceID    string    `json:"reference_id"`
	Description    string    `json:"description"`
	IdempotencyKey *string   `json:"idempotency_key,omitempty"`
}

// SnapshotData contains all portable tenant operational records.
type SnapshotData struct {
	Products            []ProductRecord            `json:"products"`
	Customers           []PartyRecord              `json:"customers"`
	Suppliers           []PartyRecord              `json:"suppliers"`
	FinanceAccounts     []FinanceAccountRecord     `json:"finance_accounts"`
	FinanceCategories   []FinanceCategoryRecord    `json:"finance_categories"`
	FinanceTransactions []FinanceTransactionRecord `json:"finance_transactions"`
}

// SnapshotCounts summarizes record counts in a snapshot or restore operation.
type SnapshotCounts struct {
	Products            int `json:"products"`
	Customers           int `json:"customers"`
	Suppliers           int `json:"suppliers"`
	FinanceAccounts     int `json:"finance_accounts"`
	FinanceCategories   int `json:"finance_categories"`
	FinanceTransactions int `json:"finance_transactions"`
}

// Snapshot is the integrity-verified, tenant-scoped backup document.
type Snapshot struct {
	SchemaVersion  string         `json:"schema_version"`
	ExportedAtUTC  time.Time      `json:"exported_at_utc"`
	TenantID       uuid.UUID      `json:"tenant_id"`
	TenantName     string         `json:"tenant_name"`
	ChecksumSHA256 string         `json:"checksum_sha256"`
	Counts         SnapshotCounts `json:"counts"`
	Data           SnapshotData   `json:"data"`
}

// RestoreRequest carries a previously exported Snapshot plus explicit human approval flags.
type RestoreRequest struct {
	Snapshot  Snapshot `json:"snapshot"`
	DryRun    bool     `json:"dry_run"`
	Confirmed bool     `json:"confirmed"`
}

// RestoreResult reports exact non-destructive merge outcomes (inserted vs already-present skipped).
type RestoreResult struct {
	DryRun        bool           `json:"dry_run"`
	Verified      bool           `json:"verified"`
	SchemaVersion string         `json:"schema_version"`
	SnapshotTotal SnapshotCounts `json:"snapshot_total"`
	Inserted      SnapshotCounts `json:"inserted"`
	Skipped       SnapshotCounts `json:"skipped"`
}

// ComputeDataChecksum returns the lowercase hex SHA-256 checksum of canonical SnapshotData JSON.
func ComputeDataChecksum(data SnapshotData) (string, error) {
	normalized := normalizeSnapshotData(data)
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("marshaling snapshot data for checksum: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyChecksum verifies a Snapshot's SHA-256 digest using constant-time comparison.
func VerifyChecksum(snap Snapshot) (bool, error) {
	expected, err := ComputeDataChecksum(snap.Data)
	if err != nil {
		return false, err
	}
	provided := strings.ToLower(strings.TrimSpace(snap.ChecksumSHA256))
	if provided == "" {
		return false, nil
	}
	return hmac.Equal([]byte(expected), []byte(provided)), nil
}

func normalizeSnapshotData(data SnapshotData) SnapshotData {
	if data.Products == nil {
		data.Products = []ProductRecord{}
	}
	if data.Customers == nil {
		data.Customers = []PartyRecord{}
	}
	if data.Suppliers == nil {
		data.Suppliers = []PartyRecord{}
	}
	if data.FinanceAccounts == nil {
		data.FinanceAccounts = []FinanceAccountRecord{}
	}
	if data.FinanceCategories == nil {
		data.FinanceCategories = []FinanceCategoryRecord{}
	}
	if data.FinanceTransactions == nil {
		data.FinanceTransactions = []FinanceTransactionRecord{}
	}
	return data
}

func countData(data SnapshotData) SnapshotCounts {
	return SnapshotCounts{
		Products:            len(data.Products),
		Customers:           len(data.Customers),
		Suppliers:           len(data.Suppliers),
		FinanceAccounts:     len(data.FinanceAccounts),
		FinanceCategories:   len(data.FinanceCategories),
		FinanceTransactions: len(data.FinanceTransactions),
	}
}

// Repository defines tenant-isolated backup export and non-destructive restore persistence.
type Repository interface {
	ExportSnapshot(ctx context.Context, tenantID uuid.UUID, tenantName string) (Snapshot, error)
	RestoreSnapshot(ctx context.Context, tenantID uuid.UUID, actorUserID string, data SnapshotData, dryRun bool) (RestoreResult, error)
}

// PostgresRepository implements Repository inside RLS-enforced database.WithTenantTx transactions.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a PostgreSQL-backed tenant backup repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// ExportSnapshot reads all tenant-owned operational data inside an RLS-scoped transaction.
func (r *PostgresRepository) ExportSnapshot(ctx context.Context, tenantID uuid.UUID, tenantName string) (Snapshot, error) {
	data := normalizeSnapshotData(SnapshotData{})

	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, name, kind, category, sku, unit_of_measure, default_price::text, status
			FROM products WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting products: %w", err)
		}
		for rows.Next() {
			var rec ProductRecord
			if err := rows.Scan(&rec.ID, &rec.Name, &rec.Kind, &rec.Category, &rec.SKU, &rec.UnitOfMeasure, &rec.DefaultPrice, &rec.Status); err != nil {
				rows.Close()
				return fmt.Errorf("scanning product: %w", err)
			}
			data.Products = append(data.Products, rec)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		cRows, err := tx.Query(ctx, `
			SELECT id, display_name, contact_info, status
			FROM customers WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting customers: %w", err)
		}
		for cRows.Next() {
			var rec PartyRecord
			if err := cRows.Scan(&rec.ID, &rec.DisplayName, &rec.ContactInfo, &rec.Status); err != nil {
				cRows.Close()
				return fmt.Errorf("scanning customer: %w", err)
			}
			data.Customers = append(data.Customers, rec)
		}
		cRows.Close()
		if err := cRows.Err(); err != nil {
			return err
		}

		sRows, err := tx.Query(ctx, `
			SELECT id, display_name, contact_info, status
			FROM suppliers WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting suppliers: %w", err)
		}
		for sRows.Next() {
			var rec PartyRecord
			if err := sRows.Scan(&rec.ID, &rec.DisplayName, &rec.ContactInfo, &rec.Status); err != nil {
				sRows.Close()
				return fmt.Errorf("scanning supplier: %w", err)
			}
			data.Suppliers = append(data.Suppliers, rec)
		}
		sRows.Close()
		if err := sRows.Err(); err != nil {
			return err
		}

		aRows, err := tx.Query(ctx, `
			SELECT id, name, account_type, currency_code, opening_balance::text, status
			FROM financial_accounts WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting financial accounts: %w", err)
		}
		for aRows.Next() {
			var rec FinanceAccountRecord
			if err := aRows.Scan(&rec.ID, &rec.Name, &rec.AccountType, &rec.CurrencyCode, &rec.OpeningBalance, &rec.Status); err != nil {
				aRows.Close()
				return fmt.Errorf("scanning financial account: %w", err)
			}
			rec.CurrencyCode = strings.TrimSpace(rec.CurrencyCode)
			data.FinanceAccounts = append(data.FinanceAccounts, rec)
		}
		aRows.Close()
		if err := aRows.Err(); err != nil {
			return err
		}

		catRows, err := tx.Query(ctx, `
			SELECT id, name, category_type, status
			FROM financial_categories WHERE tenant_id = $1 ORDER BY created_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting financial categories: %w", err)
		}
		for catRows.Next() {
			var rec FinanceCategoryRecord
			if err := catRows.Scan(&rec.ID, &rec.Name, &rec.CategoryType, &rec.Status); err != nil {
				catRows.Close()
				return fmt.Errorf("scanning financial category: %w", err)
			}
			data.FinanceCategories = append(data.FinanceCategories, rec)
		}
		catRows.Close()
		if err := catRows.Err(); err != nil {
			return err
		}

		txRows, err := tx.Query(ctx, `
			SELECT id, account_id, category_id, direction, amount::text, currency_code, occurred_at, source_type, reference_id, description, idempotency_key
			FROM financial_transactions WHERE tenant_id = $1 ORDER BY occurred_at ASC, id ASC
		`, tenantID)
		if err != nil {
			return fmt.Errorf("exporting financial transactions: %w", err)
		}
		for txRows.Next() {
			var rec FinanceTransactionRecord
			if err := txRows.Scan(
				&rec.ID, &rec.AccountID, &rec.CategoryID, &rec.Direction, &rec.Amount,
				&rec.CurrencyCode, &rec.OccurredAt, &rec.SourceType, &rec.ReferenceID, &rec.Description, &rec.IdempotencyKey,
			); err != nil {
				txRows.Close()
				return fmt.Errorf("scanning financial transaction: %w", err)
			}
			rec.CurrencyCode = strings.TrimSpace(rec.CurrencyCode)
			rec.OccurredAt = rec.OccurredAt.UTC()
			data.FinanceTransactions = append(data.FinanceTransactions, rec)
		}
		txRows.Close()
		return txRows.Err()
	})
	if err != nil {
		return Snapshot{}, err
	}

	checksum, err := ComputeDataChecksum(data)
	if err != nil {
		return Snapshot{}, err
	}

	return Snapshot{
		SchemaVersion:  CurrentSchemaVersion,
		ExportedAtUTC:  time.Now().UTC(),
		TenantID:       tenantID,
		TenantName:     tenantName,
		ChecksumSHA256: checksum,
		Counts:         countData(data),
		Data:           data,
	}, nil
}

// RestoreSnapshot merges missing records non-destructively inside an RLS-scoped transaction.
// When dryRun is true, the transaction executes inside a rolled-back savepoint so exact
// insert/skip counts are reported without mutating persisted business state.
func (r *PostgresRepository) RestoreSnapshot(ctx context.Context, tenantID uuid.UUID, actorUserID string, rawData SnapshotData, dryRun bool) (RestoreResult, error) {
	data := normalizeSnapshotData(rawData)
	res := RestoreResult{
		DryRun:        dryRun,
		Verified:      true,
		SchemaVersion: CurrentSchemaVersion,
		SnapshotTotal: countData(data),
	}

	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if dryRun {
			if _, err := tx.Exec(ctx, `SAVEPOINT cuanih_restore_dryrun`); err != nil {
				return fmt.Errorf("creating dry-run savepoint: %w", err)
			}
		}

		for _, p := range data.Products {
			tag, err := tx.Exec(ctx, `
				INSERT INTO products (id, tenant_id, name, kind, category, sku, unit_of_measure, default_price, status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9)
				ON CONFLICT DO NOTHING
			`, p.ID, tenantID, strings.TrimSpace(p.Name), p.Kind, p.Category, p.SKU, p.UnitOfMeasure, p.DefaultPrice, p.Status)
			if err != nil {
				return fmt.Errorf("restoring product %s: %w", p.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.Products++
			} else {
				res.Skipped.Products++
			}
		}

		for _, c := range data.Customers {
			tag, err := tx.Exec(ctx, `
				INSERT INTO customers (id, tenant_id, display_name, contact_info, status)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT DO NOTHING
			`, c.ID, tenantID, strings.TrimSpace(c.DisplayName), c.ContactInfo, c.Status)
			if err != nil {
				return fmt.Errorf("restoring customer %s: %w", c.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.Customers++
			} else {
				res.Skipped.Customers++
			}
		}

		for _, s := range data.Suppliers {
			tag, err := tx.Exec(ctx, `
				INSERT INTO suppliers (id, tenant_id, display_name, contact_info, status)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT DO NOTHING
			`, s.ID, tenantID, strings.TrimSpace(s.DisplayName), s.ContactInfo, s.Status)
			if err != nil {
				return fmt.Errorf("restoring supplier %s: %w", s.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.Suppliers++
			} else {
				res.Skipped.Suppliers++
			}
		}

		for _, a := range data.FinanceAccounts {
			tag, err := tx.Exec(ctx, `
				INSERT INTO financial_accounts (id, tenant_id, name, account_type, currency_code, opening_balance, status)
				VALUES ($1, $2, $3, $4, $5, $6::numeric, $7)
				ON CONFLICT DO NOTHING
			`, a.ID, tenantID, strings.TrimSpace(a.Name), a.AccountType, a.CurrencyCode, a.OpeningBalance, a.Status)
			if err != nil {
				return fmt.Errorf("restoring financial account %s: %w", a.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.FinanceAccounts++
			} else {
				res.Skipped.FinanceAccounts++
			}
		}

		for _, cat := range data.FinanceCategories {
			tag, err := tx.Exec(ctx, `
				INSERT INTO financial_categories (id, tenant_id, name, category_type, status)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT DO NOTHING
			`, cat.ID, tenantID, strings.TrimSpace(cat.Name), cat.CategoryType, cat.Status)
			if err != nil {
				return fmt.Errorf("restoring financial category %s: %w", cat.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.FinanceCategories++
			} else {
				res.Skipped.FinanceCategories++
			}
		}

		for _, ft := range data.FinanceTransactions {
			tag, err := tx.Exec(ctx, `
				INSERT INTO financial_transactions (
					id, tenant_id, account_id, category_id, direction, amount, currency_code,
					occurred_at, source_type, reference_id, description, idempotency_key, created_by
				) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10, $11, $12, $13)
				ON CONFLICT DO NOTHING
			`, ft.ID, tenantID, ft.AccountID, ft.CategoryID, ft.Direction, ft.Amount, ft.CurrencyCode,
				ft.OccurredAt.UTC(), ft.SourceType, ft.ReferenceID, ft.Description, ft.IdempotencyKey, actorUserID)
			if err != nil {
				return fmt.Errorf("restoring financial transaction %s: %w", ft.ID, err)
			}
			if tag.RowsAffected() > 0 {
				res.Inserted.FinanceTransactions++
			} else {
				res.Skipped.FinanceTransactions++
			}
		}

		if dryRun {
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT cuanih_restore_dryrun`); err != nil {
				return fmt.Errorf("rolling back dry-run savepoint: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return RestoreResult{}, err
	}
	return res, nil
}

// Handler serves owner-only tenant backup export and verified restore endpoints.
type Handler struct {
	repo    Repository
	auditor audit.Writer
	logger  *slog.Logger
}

// NewHandler creates a backup HTTP handler.
func NewHandler(repo Repository, auditor audit.Writer, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{repo: repo, auditor: auditor, logger: logger}
}

// HandleExport handles GET /api/v1/tenants/{tenant_id}/backup/export.
func (h *Handler) HandleExport(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	snap, err := h.repo.ExportSnapshot(r.Context(), tc.TenantID, tc.TenantName)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "tenant backup export failed", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to export tenant backup")
		return
	}

	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), "backup.exported", map[string]any{
		"schema_version":  snap.SchemaVersion,
		"checksum_sha256": snap.ChecksumSHA256,
		"products":        snap.Counts.Products,
		"transactions":    snap.Counts.FinanceTransactions,
	})
	httpx.WriteJSON(w, http.StatusOK, snap)
}

// HandleRestore handles POST /api/v1/tenants/{tenant_id}/backup/restore.
func (h *Handler) HandleRestore(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "tenant context unavailable")
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRestoreBodyBytes)
	var req RestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "BAD_REQUEST", "request body must be valid JSON")
		return
	}

	if strings.TrimSpace(req.Snapshot.SchemaVersion) != CurrentSchemaVersion {
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "UNSUPPORTED_SCHEMA_VERSION", "backup snapshot schema_version must be 1.0")
		return
	}

	verified, err := VerifyChecksum(req.Snapshot)
	if err != nil || !verified {
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "CHECKSUM_MISMATCH", "backup snapshot integrity checksum verification failed")
		return
	}

	if !req.DryRun && !req.Confirmed {
		httpx.WriteError(w, r, http.StatusBadRequest, "CONFIRMATION_REQUIRED", "explicit human confirmation (confirmed: true) is required to restore a backup")
		return
	}

	res, err := h.repo.RestoreSnapshot(r.Context(), tc.TenantID, id.UserID, req.Snapshot.Data, req.DryRun)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "tenant backup restore failed", slog.String("error", err.Error()))
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to restore tenant backup snapshot")
		return
	}

	action := "backup.restore_validated"
	if !req.DryRun {
		action = "backup.restored"
	}
	h.recordAudit(r.Context(), tc.TenantID, id.UserID, httpx.RequestIDFromContext(r.Context()), action, map[string]any{
		"dry_run":               req.DryRun,
		"checksum_sha256":       req.Snapshot.ChecksumSHA256,
		"inserted_products":     res.Inserted.Products,
		"inserted_transactions": res.Inserted.FinanceTransactions,
	})
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) recordAudit(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action string, meta map[string]any) {
	if h.auditor == nil {
		return
	}
	tid := tenantID
	if err := h.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: "tenant_backup",
		ResourceID:   tenantID.String(),
		Outcome:      audit.OutcomeAllowed,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		h.logger.ErrorContext(ctx, "failed to record backup audit event", slog.String("error", err.Error()))
	}
}
