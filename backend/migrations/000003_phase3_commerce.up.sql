-- Phase 3 Commerce Workflows schema (PRD FR-008 to FR-015).
-- All tenant-owned tables enforce tenant_id composite FKs, decimal-safe NUMERIC(18,4) amounts,
-- UTC TIMESTAMPTZ timestamps, source provenance, and PostgreSQL RLS policies.

CREATE TABLE business_profiles (
    id           UUID PRIMARY KEY,
    tenant_id    UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE RESTRICT,
    industry     TEXT NOT NULL DEFAULT 'general',
    capabilities JSONB NOT NULL DEFAULT '{"inventory": false}'::jsonb,
    settings     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE products (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('product', 'service')),
    category        TEXT NOT NULL DEFAULT '',
    sku             TEXT,
    unit_of_measure TEXT NOT NULL DEFAULT 'unit',
    default_price   NUMERIC(18,4) NOT NULL CHECK (default_price >= 0),
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_products_id_tenant UNIQUE (id, tenant_id)
);

CREATE UNIQUE INDEX uq_products_tenant_sku
    ON products (tenant_id, sku)
    WHERE sku IS NOT NULL AND sku <> '';
CREATE INDEX idx_products_tenant_name ON products (tenant_id, name);

CREATE TABLE customers (
    id           UUID PRIMARY KEY,
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    display_name TEXT NOT NULL,
    contact_info TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_customers_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_customers_tenant_name ON customers (tenant_id, display_name);

CREATE TABLE suppliers (
    id           UUID PRIMARY KEY,
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    display_name TEXT NOT NULL,
    contact_info TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_suppliers_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_suppliers_tenant_name ON suppliers (tenant_id, display_name);

CREATE TABLE sales (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    customer_id     UUID,
    status          TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('draft', 'completed', 'cancelled')),
    occurred_at     TIMESTAMPTZ NOT NULL,
    source_type     TEXT NOT NULL DEFAULT 'manual' CHECK (source_type IN ('manual', 'import', 'integration', 'demo')),
    idempotency_key TEXT,
    total_amount    NUMERIC(18,4) NOT NULL CHECK (total_amount >= 0),
    currency_code   CHAR(3) NOT NULL DEFAULT 'IDR',
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_sales_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_sales_customer_tenant FOREIGN KEY (customer_id, tenant_id)
        REFERENCES customers (id, tenant_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX uq_sales_tenant_idempotency
    ON sales (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_sales_tenant_occurred ON sales (tenant_id, occurred_at DESC);

CREATE TABLE sale_items (
    id         UUID PRIMARY KEY,
    tenant_id  UUID NOT NULL,
    sale_id    UUID NOT NULL,
    product_id UUID NOT NULL,
    quantity   NUMERIC(18,4) NOT NULL CHECK (quantity > 0),
    unit_price NUMERIC(18,4) NOT NULL CHECK (unit_price >= 0),
    discount   NUMERIC(18,4) NOT NULL DEFAULT 0 CHECK (discount >= 0),
    line_total NUMERIC(18,4) NOT NULL CHECK (line_total >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_sale_items_sale_tenant FOREIGN KEY (sale_id, tenant_id)
        REFERENCES sales (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT fk_sale_items_product_tenant FOREIGN KEY (product_id, tenant_id)
        REFERENCES products (id, tenant_id) ON DELETE RESTRICT
);

CREATE INDEX idx_sale_items_sale ON sale_items (tenant_id, sale_id);

CREATE TABLE purchases (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    supplier_id     UUID,
    status          TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('draft', 'completed', 'cancelled')),
    occurred_at     TIMESTAMPTZ NOT NULL,
    source_type     TEXT NOT NULL DEFAULT 'manual' CHECK (source_type IN ('manual', 'import', 'integration', 'demo')),
    idempotency_key TEXT,
    total_amount    NUMERIC(18,4) NOT NULL CHECK (total_amount >= 0),
    currency_code   CHAR(3) NOT NULL DEFAULT 'IDR',
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_purchases_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_purchases_supplier_tenant FOREIGN KEY (supplier_id, tenant_id)
        REFERENCES suppliers (id, tenant_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX uq_purchases_tenant_idempotency
    ON purchases (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_purchases_tenant_occurred ON purchases (tenant_id, occurred_at DESC);

CREATE TABLE purchase_items (
    id          UUID PRIMARY KEY,
    tenant_id   UUID NOT NULL,
    purchase_id UUID NOT NULL,
    product_id  UUID NOT NULL,
    quantity    NUMERIC(18,4) NOT NULL CHECK (quantity > 0),
    unit_cost   NUMERIC(18,4) NOT NULL CHECK (unit_cost >= 0),
    line_total  NUMERIC(18,4) NOT NULL CHECK (line_total >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_purchase_items_purchase_tenant FOREIGN KEY (purchase_id, tenant_id)
        REFERENCES purchases (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT fk_purchase_items_product_tenant FOREIGN KEY (product_id, tenant_id)
        REFERENCES products (id, tenant_id) ON DELETE RESTRICT
);

CREATE INDEX idx_purchase_items_purchase ON purchase_items (tenant_id, purchase_id);

CREATE TABLE stock_movements (
    id             UUID PRIMARY KEY,
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    product_id     UUID NOT NULL,
    movement_type  TEXT NOT NULL CHECK (movement_type IN ('in', 'out', 'adjustment')),
    quantity_delta NUMERIC(18,4) NOT NULL CHECK (quantity_delta <> 0),
    occurred_at    TIMESTAMPTZ NOT NULL,
    source_type    TEXT NOT NULL DEFAULT 'manual' CHECK (source_type IN ('manual', 'sale', 'purchase', 'import', 'adjustment')),
    reference_id   TEXT NOT NULL DEFAULT '',
    created_by     TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_stock_movements_product_tenant FOREIGN KEY (product_id, tenant_id)
        REFERENCES products (id, tenant_id) ON DELETE RESTRICT
);

CREATE INDEX idx_stock_movements_tenant_product_occurred
    ON stock_movements (tenant_id, product_id, occurred_at DESC);

-- Defense-in-depth PostgreSQL RLS policies for all Phase 3 tenant-owned tables.
ALTER TABLE business_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE products ENABLE ROW LEVEL SECURITY;
ALTER TABLE customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE suppliers ENABLE ROW LEVEL SECURITY;
ALTER TABLE sales ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE purchases ENABLE ROW LEVEL SECURITY;
ALTER TABLE purchase_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_movements ENABLE ROW LEVEL SECURITY;

CREATE POLICY business_profiles_tenant_isolation ON business_profiles
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY products_tenant_isolation ON products
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY customers_tenant_isolation ON customers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY suppliers_tenant_isolation ON suppliers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY sales_tenant_isolation ON sales
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY sale_items_tenant_isolation ON sale_items
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY purchases_tenant_isolation ON purchases
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY purchase_items_tenant_isolation ON purchase_items
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY stock_movements_tenant_isolation ON stock_movements
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

