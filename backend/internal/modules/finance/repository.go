package finance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

// Repository defines tenant-scoped persistence operations for Phase 4 finance workflows.
type Repository interface {
	CreateAccount(ctx context.Context, a Account) (Account, error)
	GetAccount(ctx context.Context, tenantID, accountID uuid.UUID) (Account, error)
	ListAccounts(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Account, int, error)
	ListAllAccounts(ctx context.Context, tenantID uuid.UUID) ([]Account, error)

	CreateCategory(ctx context.Context, c Category) (Category, error)
	GetCategory(ctx context.Context, tenantID, categoryID uuid.UUID) (Category, error)
	ListCategories(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Category, int, error)
	ListAllCategories(ctx context.Context, tenantID uuid.UUID) ([]Category, error)

	FindTransactionByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Transaction, error)
	CreateTransaction(ctx context.Context, tx Transaction) (Transaction, error)
	ListTransactions(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Transaction, int, error)
	ListTransactionsBefore(ctx context.Context, tenantID uuid.UUID, endUTCExcl time.Time) ([]Transaction, error)
}

// PostgresRepository implements Repository against PostgreSQL using parameterized queries.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a PostgreSQL-backed finance repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func mapPGError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: %s", ErrConflict, pgErr.ConstraintName)
		case "23503":
			return fmt.Errorf("%w: %s", ErrInvalidReference, pgErr.ConstraintName)
		}
	}
	return err
}

func (r *PostgresRepository) CreateAccount(ctx context.Context, a Account) (Account, error) {
	err := database.WithTenantTx(ctx, r.pool, a.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			INSERT INTO financial_accounts (id, tenant_id, name, account_type, currency_code, opening_balance, status)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7)
			RETURNING created_at, updated_at
		`
		return tx.QueryRow(ctx, q,
			a.ID, a.TenantID, a.Name, a.AccountType, a.CurrencyCode, a.OpeningBalance, a.Status,
		).Scan(&a.CreatedAt, &a.UpdatedAt)
	})
	if err != nil {
		return Account{}, fmt.Errorf("creating financial account: %w", mapPGError(err))
	}
	return a, nil
}

func (r *PostgresRepository) GetAccount(ctx context.Context, tenantID, accountID uuid.UUID) (Account, error) {
	const q = `
		SELECT id, tenant_id, name, account_type, currency_code, opening_balance::text, status, created_at, updated_at
		FROM financial_accounts
		WHERE tenant_id = $1 AND id = $2
	`
	var a Account
	err := r.pool.QueryRow(ctx, q, tenantID, accountID).Scan(
		&a.ID, &a.TenantID, &a.Name, &a.AccountType, &a.CurrencyCode, &a.OpeningBalance, &a.Status, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Account{}, ErrNotFound
		}
		return Account{}, fmt.Errorf("querying financial account: %w", err)
	}
	return a, nil
}

func (r *PostgresRepository) ListAccounts(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Account, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM financial_accounts WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting financial accounts: %w", err)
	}
	const q = `
		SELECT id, tenant_id, name, account_type, currency_code, opening_balance::text, status, created_at, updated_at
		FROM financial_accounts
		WHERE tenant_id = $1
		ORDER BY name ASC, id ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing financial accounts: %w", err)
	}
	defer rows.Close()

	items := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.TenantID, &a.Name, &a.AccountType, &a.CurrencyCode, &a.OpeningBalance, &a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning financial account: %w", err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating financial accounts: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) ListAllAccounts(ctx context.Context, tenantID uuid.UUID) ([]Account, error) {
	const q = `
		SELECT id, tenant_id, name, account_type, currency_code, opening_balance::text, status, created_at, updated_at
		FROM financial_accounts
		WHERE tenant_id = $1
		ORDER BY name ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID)
	if err != nil {
		return nil, fmt.Errorf("listing all financial accounts: %w", err)
	}
	defer rows.Close()

	items := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.TenantID, &a.Name, &a.AccountType, &a.CurrencyCode, &a.OpeningBalance, &a.Status, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning financial account: %w", err)
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating all financial accounts: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) CreateCategory(ctx context.Context, c Category) (Category, error) {
	err := database.WithTenantTx(ctx, r.pool, c.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		const q = `
			INSERT INTO financial_categories (id, tenant_id, name, category_type, status)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING created_at, updated_at
		`
		return tx.QueryRow(ctx, q, c.ID, c.TenantID, c.Name, c.CategoryType, c.Status).
			Scan(&c.CreatedAt, &c.UpdatedAt)
	})
	if err != nil {
		return Category{}, fmt.Errorf("creating financial category: %w", mapPGError(err))
	}
	return c, nil
}

func (r *PostgresRepository) GetCategory(ctx context.Context, tenantID, categoryID uuid.UUID) (Category, error) {
	const q = `
		SELECT id, tenant_id, name, category_type, status, created_at, updated_at
		FROM financial_categories
		WHERE tenant_id = $1 AND id = $2
	`
	var c Category
	err := r.pool.QueryRow(ctx, q, tenantID, categoryID).Scan(
		&c.ID, &c.TenantID, &c.Name, &c.CategoryType, &c.Status, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Category{}, ErrNotFound
		}
		return Category{}, fmt.Errorf("querying financial category: %w", err)
	}
	return c, nil
}

func (r *PostgresRepository) ListCategories(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Category, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM financial_categories WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting financial categories: %w", err)
	}
	const q = `
		SELECT id, tenant_id, name, category_type, status, created_at, updated_at
		FROM financial_categories
		WHERE tenant_id = $1
		ORDER BY category_type ASC, name ASC, id ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing financial categories: %w", err)
	}
	defer rows.Close()

	items := make([]Category, 0)
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Name, &c.CategoryType, &c.Status, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning financial category: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating financial categories: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) ListAllCategories(ctx context.Context, tenantID uuid.UUID) ([]Category, error) {
	const q = `
		SELECT id, tenant_id, name, category_type, status, created_at, updated_at
		FROM financial_categories
		WHERE tenant_id = $1
		ORDER BY category_type ASC, name ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID)
	if err != nil {
		return nil, fmt.Errorf("listing all financial categories: %w", err)
	}
	defer rows.Close()

	items := make([]Category, 0)
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Name, &c.CategoryType, &c.Status, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning financial category: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating all financial categories: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) FindTransactionByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Transaction, error) {
	const q = `
		SELECT id, tenant_id, account_id, category_id, direction, amount::text, currency_code, occurred_at, source_type, reference_id, description, idempotency_key, created_by, created_at
		FROM financial_transactions
		WHERE tenant_id = $1 AND idempotency_key = $2
	`
	var tx Transaction
	err := r.pool.QueryRow(ctx, q, tenantID, key).Scan(
		&tx.ID, &tx.TenantID, &tx.AccountID, &tx.CategoryID, &tx.Direction, &tx.Amount, &tx.CurrencyCode,
		&tx.OccurredAt, &tx.SourceType, &tx.ReferenceID, &tx.Description, &tx.IdempotencyKey, &tx.CreatedBy, &tx.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("querying transaction by idempotency key: %w", err)
	}
	return &tx, nil
}

func (r *PostgresRepository) CreateTransaction(ctx context.Context, txRec Transaction) (Transaction, error) {
	err := database.WithTenantTx(ctx, r.pool, txRec.TenantID, func(ctx context.Context, dbTx pgx.Tx) error {
		const q = `
			INSERT INTO financial_transactions (
				id, tenant_id, account_id, category_id, direction, amount, currency_code, occurred_at, source_type, reference_id, description, idempotency_key, created_by
			) VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10, $11, $12, $13)
			RETURNING created_at
		`
		return dbTx.QueryRow(ctx, q,
			txRec.ID, txRec.TenantID, txRec.AccountID, txRec.CategoryID, txRec.Direction, txRec.Amount, txRec.CurrencyCode,
			txRec.OccurredAt, txRec.SourceType, txRec.ReferenceID, txRec.Description, txRec.IdempotencyKey, txRec.CreatedBy,
		).Scan(&txRec.CreatedAt)
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("creating financial transaction: %w", mapPGError(err))
	}
	return txRec, nil
}

func (r *PostgresRepository) ListTransactions(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Transaction, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM financial_transactions WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting financial transactions: %w", err)
	}
	const q = `
		SELECT id, tenant_id, account_id, category_id, direction, amount::text, currency_code, occurred_at, source_type, reference_id, description, idempotency_key, created_by, created_at
		FROM financial_transactions
		WHERE tenant_id = $1
		ORDER BY occurred_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing financial transactions: %w", err)
	}
	defer rows.Close()

	items := make([]Transaction, 0)
	for rows.Next() {
		var tx Transaction
		if err := rows.Scan(
			&tx.ID, &tx.TenantID, &tx.AccountID, &tx.CategoryID, &tx.Direction, &tx.Amount, &tx.CurrencyCode,
			&tx.OccurredAt, &tx.SourceType, &tx.ReferenceID, &tx.Description, &tx.IdempotencyKey, &tx.CreatedBy, &tx.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning financial transaction: %w", err)
		}
		items = append(items, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating financial transactions: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) ListTransactionsBefore(ctx context.Context, tenantID uuid.UUID, endUTCExcl time.Time) ([]Transaction, error) {
	items := make([]Transaction, 0)
	err := database.WithTenantTx(ctx, r.pool, tenantID, func(ctx context.Context, dbTx pgx.Tx) error {
		const q = `
			SELECT id, tenant_id, account_id, category_id, direction, amount::text, currency_code, occurred_at, source_type, reference_id, description, idempotency_key, created_by, created_at
			FROM financial_transactions
			WHERE tenant_id = $1 AND occurred_at < $2
			ORDER BY occurred_at ASC, id ASC
		`
		rows, err := dbTx.Query(ctx, q, tenantID, endUTCExcl)
		if err != nil {
			return fmt.Errorf("listing transactions before %s: %w", endUTCExcl.Format(time.RFC3339), err)
		}
		defer rows.Close()

		for rows.Next() {
			var txRec Transaction
			if err := rows.Scan(
				&txRec.ID, &txRec.TenantID, &txRec.AccountID, &txRec.CategoryID, &txRec.Direction, &txRec.Amount, &txRec.CurrencyCode,
				&txRec.OccurredAt, &txRec.SourceType, &txRec.ReferenceID, &txRec.Description, &txRec.IdempotencyKey, &txRec.CreatedBy, &txRec.CreatedAt,
			); err != nil {
				return fmt.Errorf("scanning financial transaction: %w", err)
			}
			items = append(items, txRec)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}
