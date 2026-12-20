package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository defines tenant-scoped persistence operations for Phase 3 commerce workflows.
type Repository interface {
	GetCapabilities(ctx context.Context, tenantID uuid.UUID) (Capabilities, error)
	UpsertCapabilities(ctx context.Context, tenantID uuid.UUID, caps Capabilities) (Capabilities, error)

	CreateProduct(ctx context.Context, p Product) (Product, error)
	GetProduct(ctx context.Context, tenantID, productID uuid.UUID) (Product, error)
	ListProducts(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Product, int, error)

	CreateCustomer(ctx context.Context, c Customer) (Customer, error)
	ListCustomers(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Customer, int, error)

	CreateSupplier(ctx context.Context, s Supplier) (Supplier, error)
	ListSuppliers(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Supplier, int, error)

	FindSaleByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Sale, error)
	CreateSale(ctx context.Context, sale Sale) (Sale, error)
	ListSales(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Sale, int, error)

	FindPurchaseByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Purchase, error)
	CreatePurchase(ctx context.Context, purchase Purchase) (Purchase, error)
	ListPurchases(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Purchase, int, error)

	CreateStockMovement(ctx context.Context, mv StockMovement) (StockMovement, error)
	ListStockMovements(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]StockMovement, int, error)
}

// PostgresRepository implements Repository against PostgreSQL using parameterized queries and transactions.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a PostgreSQL-backed commerce repository.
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

func (r *PostgresRepository) GetCapabilities(ctx context.Context, tenantID uuid.UUID) (Capabilities, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx,
		"SELECT capabilities FROM business_profiles WHERE tenant_id = $1",
		tenantID,
	).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Capabilities{Inventory: false}, nil
		}
		return Capabilities{}, fmt.Errorf("querying business profile capabilities: %w", err)
	}
	var caps Capabilities
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &caps); err != nil {
			return Capabilities{}, fmt.Errorf("decoding capabilities: %w", err)
		}
	}
	return caps, nil
}

func (r *PostgresRepository) UpsertCapabilities(ctx context.Context, tenantID uuid.UUID, caps Capabilities) (Capabilities, error) {
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return Capabilities{}, fmt.Errorf("encoding capabilities: %w", err)
	}
	const q = `
		INSERT INTO business_profiles (id, tenant_id, capabilities)
		VALUES ($1, $2, $3::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE
		SET capabilities = EXCLUDED.capabilities, updated_at = NOW()
	`
	if _, err := r.pool.Exec(ctx, q, uuid.New(), tenantID, capsJSON); err != nil {
		return Capabilities{}, fmt.Errorf("upserting capabilities: %w", mapPGError(err))
	}
	return caps, nil
}

func (r *PostgresRepository) CreateProduct(ctx context.Context, p Product) (Product, error) {
	const q = `
		INSERT INTO products (id, tenant_id, name, kind, category, sku, unit_of_measure, default_price, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9)
		RETURNING created_at, updated_at
	`
	err := r.pool.QueryRow(ctx, q,
		p.ID, p.TenantID, p.Name, p.Kind, p.Category, p.SKU, p.UnitOfMeasure, p.DefaultPrice, p.Status,
	).Scan(&p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Product{}, fmt.Errorf("creating product: %w", mapPGError(err))
	}
	return p, nil
}

func (r *PostgresRepository) GetProduct(ctx context.Context, tenantID, productID uuid.UUID) (Product, error) {
	const q = `
		SELECT id, tenant_id, name, kind, category, sku, unit_of_measure, default_price::text, status, created_at, updated_at
		FROM products
		WHERE tenant_id = $1 AND id = $2
	`
	var p Product
	err := r.pool.QueryRow(ctx, q, tenantID, productID).Scan(
		&p.ID, &p.TenantID, &p.Name, &p.Kind, &p.Category, &p.SKU, &p.UnitOfMeasure,
		&p.DefaultPrice, &p.Status, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Product{}, ErrNotFound
		}
		return Product{}, fmt.Errorf("querying product: %w", err)
	}
	return p, nil
}

func (r *PostgresRepository) ListProducts(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Product, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM products WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting products: %w", err)
	}
	const q = `
		SELECT id, tenant_id, name, kind, category, sku, unit_of_measure, default_price::text, status, created_at, updated_at
		FROM products
		WHERE tenant_id = $1
		ORDER BY name ASC, id ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing products: %w", err)
	}
	defer rows.Close()

	items := make([]Product, 0)
	for rows.Next() {
		var p Product
		if err := rows.Scan(
			&p.ID, &p.TenantID, &p.Name, &p.Kind, &p.Category, &p.SKU, &p.UnitOfMeasure,
			&p.DefaultPrice, &p.Status, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning product: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating products: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) CreateCustomer(ctx context.Context, c Customer) (Customer, error) {
	const q = `
		INSERT INTO customers (id, tenant_id, display_name, contact_info, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at
	`
	if err := r.pool.QueryRow(ctx, q, c.ID, c.TenantID, c.DisplayName, c.ContactInfo, c.Status).
		Scan(&c.CreatedAt, &c.UpdatedAt); err != nil {
		return Customer{}, fmt.Errorf("creating customer: %w", mapPGError(err))
	}
	return c, nil
}

func (r *PostgresRepository) ListCustomers(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Customer, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM customers WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting customers: %w", err)
	}
	const q = `
		SELECT id, tenant_id, display_name, contact_info, status, created_at, updated_at
		FROM customers
		WHERE tenant_id = $1
		ORDER BY display_name ASC, id ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing customers: %w", err)
	}
	defer rows.Close()

	items := make([]Customer, 0)
	for rows.Next() {
		var c Customer
		if err := rows.Scan(&c.ID, &c.TenantID, &c.DisplayName, &c.ContactInfo, &c.Status, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning customer: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating customers: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) CreateSupplier(ctx context.Context, s Supplier) (Supplier, error) {
	const q = `
		INSERT INTO suppliers (id, tenant_id, display_name, contact_info, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at
	`
	if err := r.pool.QueryRow(ctx, q, s.ID, s.TenantID, s.DisplayName, s.ContactInfo, s.Status).
		Scan(&s.CreatedAt, &s.UpdatedAt); err != nil {
		return Supplier{}, fmt.Errorf("creating supplier: %w", mapPGError(err))
	}
	return s, nil
}

func (r *PostgresRepository) ListSuppliers(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Supplier, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM suppliers WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting suppliers: %w", err)
	}
	const q = `
		SELECT id, tenant_id, display_name, contact_info, status, created_at, updated_at
		FROM suppliers
		WHERE tenant_id = $1
		ORDER BY display_name ASC, id ASC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing suppliers: %w", err)
	}
	defer rows.Close()

	items := make([]Supplier, 0)
	for rows.Next() {
		var s Supplier
		if err := rows.Scan(&s.ID, &s.TenantID, &s.DisplayName, &s.ContactInfo, &s.Status, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning supplier: %w", err)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating suppliers: %w", err)
	}
	return items, total, nil
}

func (r *PostgresRepository) FindSaleByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Sale, error) {
	const q = `
		SELECT id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount::text, currency_code, created_by, created_at, updated_at
		FROM sales
		WHERE tenant_id = $1 AND idempotency_key = $2
	`
	var s Sale
	err := r.pool.QueryRow(ctx, q, tenantID, key).Scan(
		&s.ID, &s.TenantID, &s.CustomerID, &s.Status, &s.OccurredAt, &s.SourceType,
		&s.IdempotencyKey, &s.TotalAmount, &s.CurrencyCode, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("querying sale by idempotency key: %w", err)
	}
	items, err := r.loadSaleItems(ctx, tenantID, s.ID)
	if err != nil {
		return nil, err
	}
	s.Items = items
	return &s, nil
}

func (r *PostgresRepository) CreateSale(ctx context.Context, sale Sale) (Sale, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Sale{}, fmt.Errorf("starting sale transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const saleQ = `
		INSERT INTO sales (id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10)
		RETURNING created_at, updated_at
	`
	if err := tx.QueryRow(ctx, saleQ,
		sale.ID, sale.TenantID, sale.CustomerID, sale.Status, sale.OccurredAt,
		sale.SourceType, sale.IdempotencyKey, sale.TotalAmount, sale.CurrencyCode, sale.CreatedBy,
	).Scan(&sale.CreatedAt, &sale.UpdatedAt); err != nil {
		return Sale{}, fmt.Errorf("inserting sale: %w", mapPGError(err))
	}

	const itemQ = `
		INSERT INTO sale_items (id, tenant_id, sale_id, product_id, quantity, unit_price, discount, line_total)
		VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8::numeric)
	`
	for _, item := range sale.Items {
		if _, err := tx.Exec(ctx, itemQ,
			item.ID, sale.TenantID, sale.ID, item.ProductID,
			item.Quantity, item.UnitPrice, item.Discount, item.LineTotal,
		); err != nil {
			return Sale{}, fmt.Errorf("inserting sale item: %w", mapPGError(err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Sale{}, fmt.Errorf("committing sale transaction: %w", err)
	}
	return sale, nil
}

func (r *PostgresRepository) ListSales(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Sale, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM sales WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting sales: %w", err)
	}
	const q = `
		SELECT id, tenant_id, customer_id, status, occurred_at, source_type, idempotency_key, total_amount::text, currency_code, created_by, created_at, updated_at
		FROM sales
		WHERE tenant_id = $1
		ORDER BY occurred_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing sales: %w", err)
	}
	defer rows.Close()

	sales := make([]Sale, 0)
	for rows.Next() {
		var s Sale
		if err := rows.Scan(
			&s.ID, &s.TenantID, &s.CustomerID, &s.Status, &s.OccurredAt, &s.SourceType,
			&s.IdempotencyKey, &s.TotalAmount, &s.CurrencyCode, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning sale: %w", err)
		}
		sales = append(sales, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating sales: %w", err)
	}

	for i := range sales {
		items, err := r.loadSaleItems(ctx, tenantID, sales[i].ID)
		if err != nil {
			return nil, 0, err
		}
		sales[i].Items = items
	}
	return sales, total, nil
}

func (r *PostgresRepository) loadSaleItems(ctx context.Context, tenantID, saleID uuid.UUID) ([]SaleItem, error) {
	const q = `
		SELECT id, sale_id, product_id, quantity::text, unit_price::text, discount::text, line_total::text
		FROM sale_items
		WHERE tenant_id = $1 AND sale_id = $2
		ORDER BY created_at ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID, saleID)
	if err != nil {
		return nil, fmt.Errorf("querying sale items: %w", err)
	}
	defer rows.Close()

	items := make([]SaleItem, 0)
	for rows.Next() {
		var item SaleItem
		if err := rows.Scan(&item.ID, &item.SaleID, &item.ProductID, &item.Quantity, &item.UnitPrice, &item.Discount, &item.LineTotal); err != nil {
			return nil, fmt.Errorf("scanning sale item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating sale items: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) FindPurchaseByIdempotencyKey(ctx context.Context, tenantID uuid.UUID, key string) (*Purchase, error) {
	const q = `
		SELECT id, tenant_id, supplier_id, status, occurred_at, source_type, idempotency_key, total_amount::text, currency_code, created_by, created_at, updated_at
		FROM purchases
		WHERE tenant_id = $1 AND idempotency_key = $2
	`
	var p Purchase
	err := r.pool.QueryRow(ctx, q, tenantID, key).Scan(
		&p.ID, &p.TenantID, &p.SupplierID, &p.Status, &p.OccurredAt, &p.SourceType,
		&p.IdempotencyKey, &p.TotalAmount, &p.CurrencyCode, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("querying purchase by idempotency key: %w", err)
	}
	items, err := r.loadPurchaseItems(ctx, tenantID, p.ID)
	if err != nil {
		return nil, err
	}
	p.Items = items
	return &p, nil
}

func (r *PostgresRepository) CreatePurchase(ctx context.Context, purchase Purchase) (Purchase, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Purchase{}, fmt.Errorf("starting purchase transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const purchaseQ = `
		INSERT INTO purchases (id, tenant_id, supplier_id, status, occurred_at, source_type, idempotency_key, total_amount, currency_code, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10)
		RETURNING created_at, updated_at
	`
	if err := tx.QueryRow(ctx, purchaseQ,
		purchase.ID, purchase.TenantID, purchase.SupplierID, purchase.Status, purchase.OccurredAt,
		purchase.SourceType, purchase.IdempotencyKey, purchase.TotalAmount, purchase.CurrencyCode, purchase.CreatedBy,
	).Scan(&purchase.CreatedAt, &purchase.UpdatedAt); err != nil {
		return Purchase{}, fmt.Errorf("inserting purchase: %w", mapPGError(err))
	}

	const itemQ = `
		INSERT INTO purchase_items (id, tenant_id, purchase_id, product_id, quantity, unit_cost, line_total)
		VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric)
	`
	for _, item := range purchase.Items {
		if _, err := tx.Exec(ctx, itemQ,
			item.ID, purchase.TenantID, purchase.ID, item.ProductID,
			item.Quantity, item.UnitCost, item.LineTotal,
		); err != nil {
			return Purchase{}, fmt.Errorf("inserting purchase item: %w", mapPGError(err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Purchase{}, fmt.Errorf("committing purchase transaction: %w", err)
	}
	return purchase, nil
}

func (r *PostgresRepository) ListPurchases(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]Purchase, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM purchases WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting purchases: %w", err)
	}
	const q = `
		SELECT id, tenant_id, supplier_id, status, occurred_at, source_type, idempotency_key, total_amount::text, currency_code, created_by, created_at, updated_at
		FROM purchases
		WHERE tenant_id = $1
		ORDER BY occurred_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing purchases: %w", err)
	}
	defer rows.Close()

	purchases := make([]Purchase, 0)
	for rows.Next() {
		var p Purchase
		if err := rows.Scan(
			&p.ID, &p.TenantID, &p.SupplierID, &p.Status, &p.OccurredAt, &p.SourceType,
			&p.IdempotencyKey, &p.TotalAmount, &p.CurrencyCode, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning purchase: %w", err)
		}
		purchases = append(purchases, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating purchases: %w", err)
	}

	for i := range purchases {
		items, err := r.loadPurchaseItems(ctx, tenantID, purchases[i].ID)
		if err != nil {
			return nil, 0, err
		}
		purchases[i].Items = items
	}
	return purchases, total, nil
}

func (r *PostgresRepository) loadPurchaseItems(ctx context.Context, tenantID, purchaseID uuid.UUID) ([]PurchaseItem, error) {
	const q = `
		SELECT id, purchase_id, product_id, quantity::text, unit_cost::text, line_total::text
		FROM purchase_items
		WHERE tenant_id = $1 AND purchase_id = $2
		ORDER BY created_at ASC, id ASC
	`
	rows, err := r.pool.Query(ctx, q, tenantID, purchaseID)
	if err != nil {
		return nil, fmt.Errorf("querying purchase items: %w", err)
	}
	defer rows.Close()

	items := make([]PurchaseItem, 0)
	for rows.Next() {
		var item PurchaseItem
		if err := rows.Scan(&item.ID, &item.PurchaseID, &item.ProductID, &item.Quantity, &item.UnitCost, &item.LineTotal); err != nil {
			return nil, fmt.Errorf("scanning purchase item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating purchase items: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) CreateStockMovement(ctx context.Context, mv StockMovement) (StockMovement, error) {
	const q = `
		INSERT INTO stock_movements (id, tenant_id, product_id, movement_type, quantity_delta, occurred_at, source_type, reference_id, created_by)
		VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9)
		RETURNING created_at
	`
	if err := r.pool.QueryRow(ctx, q,
		mv.ID, mv.TenantID, mv.ProductID, mv.MovementType, mv.QuantityDelta,
		mv.OccurredAt, mv.SourceType, mv.ReferenceID, mv.CreatedBy,
	).Scan(&mv.CreatedAt); err != nil {
		return StockMovement{}, fmt.Errorf("creating stock movement: %w", mapPGError(err))
	}
	return mv, nil
}

func (r *PostgresRepository) ListStockMovements(ctx context.Context, tenantID uuid.UUID, limit, offset int) ([]StockMovement, int, error) {
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE tenant_id = $1", tenantID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting stock movements: %w", err)
	}
	const q = `
		SELECT id, tenant_id, product_id, movement_type, quantity_delta::text, occurred_at, source_type, reference_id, created_by, created_at
		FROM stock_movements
		WHERE tenant_id = $1
		ORDER BY occurred_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, q, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing stock movements: %w", err)
	}
	defer rows.Close()

	items := make([]StockMovement, 0)
	for rows.Next() {
		var mv StockMovement
		if err := rows.Scan(
			&mv.ID, &mv.TenantID, &mv.ProductID, &mv.MovementType, &mv.QuantityDelta,
			&mv.OccurredAt, &mv.SourceType, &mv.ReferenceID, &mv.CreatedBy, &mv.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning stock movement: %w", err)
		}
		items = append(items, mv)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating stock movements: %w", err)
	}
	return items, total, nil
}

