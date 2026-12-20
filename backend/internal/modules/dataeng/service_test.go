package dataeng

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
)

type memRepo struct {
	mu       sync.Mutex
	imports  []DataImport
	errors   map[uuid.UUID][]ImportRowError
	datasets []Dataset
}

func newMemRepo() *memRepo {
	return &memRepo{errors: map[uuid.UUID][]ImportRowError{}}
}

func (m *memRepo) FindImportByHashOrKey(_ context.Context, tenantID uuid.UUID, entityType, hash, idemKey string) (*DataImport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.imports {
		imp := m.imports[i]
		if imp.TenantID != tenantID {
			continue
		}
		if (imp.EntityType == entityType && imp.ContentSHA256 == hash) ||
			(idemKey != "" && imp.IdempotencyKey != nil && *imp.IdempotencyKey == idemKey) {
			cp := imp
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memRepo) CreateImportWithErrors(_ context.Context, imp DataImport, rowErrors []ImportRowError) (DataImport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.imports = append(m.imports, imp)
	m.errors[imp.ID] = append([]ImportRowError{}, rowErrors...)
	return imp, nil
}

func (m *memRepo) GetImport(_ context.Context, tenantID, importID uuid.UUID) (DataImport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, imp := range m.imports {
		if imp.TenantID == tenantID && imp.ID == importID {
			return imp, nil
		}
	}
	return DataImport{}, ErrNotFound
}

func (m *memRepo) ListImports(_ context.Context, tenantID uuid.UUID, _, _ int) ([]DataImport, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DataImport
	for _, imp := range m.imports {
		if imp.TenantID == tenantID {
			out = append(out, imp)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) ListImportRowErrors(_ context.Context, tenantID, importID uuid.UUID, _, _ int) ([]ImportRowError, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ImportRowError
	for _, re := range m.errors[importID] {
		if re.TenantID == tenantID {
			out = append(out, re)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) CreateDataset(_ context.Context, ds Dataset) (Dataset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.datasets {
		if existing.TenantID == ds.TenantID && existing.Name == ds.Name && existing.Version == ds.Version {
			return Dataset{}, ErrConflict
		}
	}
	m.datasets = append(m.datasets, ds)
	return ds, nil
}

func (m *memRepo) ListDatasets(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Dataset, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Dataset
	for _, ds := range m.datasets {
		if ds.TenantID == tenantID {
			out = append(out, ds)
		}
	}
	return out, len(out), nil
}

func TestService_ImportCSV_PartialErrorsDuplicateAndIdempotency(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	svc := NewService(repo, nil, nil)
	tenantA := uuid.New()
	tenantB := uuid.New()

	csvPayload := "name,kind,sku,default_price\n" +
		"Kopi Arabika,product,SKU-001,25000.00\n" +
		"Bad Price,product,SKU-002,-500\n" +
		"Dup SKU,product,SKU-001,10000\n" +
		"Jasa Antar,service,,15000\n"

	imp, errs, replayed, err := svc.ImportCSV(context.Background(), tenantA, "usr-a", "req-1", "", ImportCSVInput{
		EntityType: "products",
		SourceName: "catalog.csv",
		SourceType: "import",
		CSVContent: csvPayload,
	})
	if err != nil || replayed {
		t.Fatalf("expected fresh import, replayed=%v err=%v", replayed, err)
	}
	if imp.Status != "completed_with_errors" || imp.TotalRows != 4 || imp.ValidRows != 2 || imp.ErrorRows != 2 {
		t.Fatalf("unexpected import counts: %+v", imp)
	}
	if len(errs) != 2 {
		t.Fatalf("expected 2 row errors, got %d (%+v)", len(errs), errs)
	}

	// Re-importing identical CSV (even with CRLF endings) replays idempotently without duplicating.
	impReplay, _, replayed2, err := svc.ImportCSV(context.Background(), tenantA, "usr-a", "req-2", "", ImportCSVInput{
		EntityType: "products",
		SourceName: "catalog_copy.csv",
		SourceType: "import",
		CSVContent: "name,kind,sku,default_price\r\nKopi Arabika,product,SKU-001,25000.00\r\nBad Price,product,SKU-002,-500\r\nDup SKU,product,SKU-001,10000\r\nJasa Antar,service,,15000\r\n",
	})
	if err != nil || !replayed2 || impReplay.ID != imp.ID {
		t.Fatalf("expected content-hash idempotent replay, replayed=%v id=%s err=%v", replayed2, impReplay.ID, err)
	}

	// Tenant B cannot view Tenant A's import row errors.
	if _, err := svc.ListImportRowErrors(context.Background(), tenantB, imp.ID, 20, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant import error read, got %v", err)
	}
}

func TestService_RegisterDataset_QualityGatesAndDemoLabeling(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	svc := NewService(repo, nil, nil)
	tenantA := uuid.New()

	// 1. Clean production dataset passes all gates.
	dsProd, err := svc.RegisterDataset(context.Background(), tenantA, "usr-a", "req-1", RegisterDatasetInput{
		Name: "daily_sales", Version: "v1.0.0", DatasetKind: "commerce_demand", DataOrigin: "production",
		RowCount: 100, MissingRowCount: 2, DuplicateCount: 0, ObservedDays: 30, MaxDateGapDays: 1,
	})
	if err != nil {
		t.Fatalf("registering eligible dataset: %v", err)
	}
	if dsProd.Status != "eligible" || dsProd.QualityReport["production_model_eligible"] != true {
		t.Fatalf("expected eligible production dataset, got %+v", dsProd)
	}

	// 2. Demo dataset is explicitly flagged non-production even if structural checks pass.
	dsDemo, err := svc.RegisterDataset(context.Background(), tenantA, "usr-a", "req-2", RegisterDatasetInput{
		Name: "demo_sales", Version: "v1.0.0", DatasetKind: "commerce_demand", DataOrigin: "demo",
		RowCount: 100, MissingRowCount: 0, DuplicateCount: 0, ObservedDays: 30, MaxDateGapDays: 0,
	})
	if err != nil {
		t.Fatalf("registering demo dataset: %v", err)
	}
	if dsDemo.QualityReport["is_demo_or_synthetic"] != true || dsDemo.QualityReport["production_model_eligible"] != false {
		t.Fatalf("expected demo dataset marked non-production, got %+v", dsDemo.QualityReport)
	}

	// 3. Insufficient history + date gap + high missingness -> rejected.
	dsBad, err := svc.RegisterDataset(context.Background(), tenantA, "usr-a", "req-3", RegisterDatasetInput{
		Name: "sparse_sales", Version: "v1.0.0", DatasetKind: "commerce_demand", DataOrigin: "imported",
		RowCount: 20, MissingRowCount: 5, DuplicateCount: 3, ObservedDays: 7, MaxDateGapDays: 12,
	})
	if err != nil {
		t.Fatalf("registering rejected dataset: %v", err)
	}
	if dsBad.Status != "rejected" {
		t.Fatalf("expected rejected dataset, got %q (%+v)", dsBad.Status, dsBad.QualityReport)
	}
}
