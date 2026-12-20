package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type stubBackupRepo struct {
	snap      Snapshot
	restored  bool
	lastDry   bool
	restoreFn func(dryRun bool) RestoreResult
}

func (s *stubBackupRepo) ExportSnapshot(_ context.Context, tenantID uuid.UUID, tenantName string) (Snapshot, error) {
	if s.snap.SchemaVersion != "" {
		return s.snap, nil
	}
	data := normalizeSnapshotData(SnapshotData{
		Products: []ProductRecord{
			{ID: uuid.New(), Name: "Kopi Gayo", Kind: "product", Category: "Coffee", UnitOfMeasure: "bag", DefaultPrice: "55000.0000", Status: "active"},
		},
	})
	sum, _ := ComputeDataChecksum(data)
	return Snapshot{
		SchemaVersion:  CurrentSchemaVersion,
		ExportedAtUTC:  time.Now().UTC(),
		TenantID:       tenantID,
		TenantName:     tenantName,
		ChecksumSHA256: sum,
		Counts:         countData(data),
		Data:           data,
	}, nil
}

func (s *stubBackupRepo) RestoreSnapshot(_ context.Context, _ uuid.UUID, _ string, data SnapshotData, dryRun bool) (RestoreResult, error) {
	s.restored = true
	s.lastDry = dryRun
	if s.restoreFn != nil {
		return s.restoreFn(dryRun), nil
	}
	return RestoreResult{
		DryRun:        dryRun,
		Verified:      true,
		SchemaVersion: CurrentSchemaVersion,
		SnapshotTotal: countData(data),
		Inserted:      countData(data),
	}, nil
}

type stubAuditor struct{ actions []string }

func (a *stubAuditor) Record(_ context.Context, ev audit.Event) error {
	a.actions = append(a.actions, ev.Action)
	return nil
}

func withAuthContext(r *http.Request, tenantID uuid.UUID) *http.Request {
	ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: "owner-1", Email: "owner@toko.id"})
	ctx = tenancy.WithTenantContext(ctx, tenancy.TenantContext{
		TenantID:   tenantID,
		TenantName: "Toko Uji",
		Role:       "owner",
	})
	return r.WithContext(ctx)
}

func TestHandler_ExportAndRestoreGuards(t *testing.T) {
	tenantID := uuid.New()
	repo := &stubBackupRepo{}
	aud := &stubAuditor{}
	h := NewHandler(repo, aud, nil)

	// 1. Export produces verifiable checksum + audit entry.
	expReq := withAuthContext(httptest.NewRequest(http.MethodGet, "/api/v1/tenants/"+tenantID.String()+"/backup/export", nil), tenantID)
	expRec := httptest.NewRecorder()
	h.HandleExport(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on export, got %d: %s", expRec.Code, expRec.Body.String())
	}
	var snap Snapshot
	if err := json.Unmarshal(expRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal exported snapshot: %v", err)
	}
	ok, err := VerifyChecksum(snap)
	if err != nil || !ok {
		t.Fatalf("expected exported snapshot checksum to verify cleanly (ok=%v err=%v)", ok, err)
	}

	// 2. Tampering with snapshot data must fail checksum verification with 422.
	tampered := snap
	tampered.Data.Products = append([]ProductRecord(nil), snap.Data.Products...)
	tampered.Data.Products[0].DefaultPrice = "999999.0000"
	bodyTampered, _ := json.Marshal(RestoreRequest{Snapshot: tampered, DryRun: true})
	tampReq := withAuthContext(httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantID.String()+"/backup/restore", bytes.NewReader(bodyTampered)), tenantID)
	tampRec := httptest.NewRecorder()
	h.HandleRestore(tampRec, tampReq)
	if tampRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on tampered checksum, got %d: %s", tampRec.Code, tampRec.Body.String())
	}

	// 3. Non-dry-run restore without explicit human confirmation must fail with 400.
	bodyUnconfirmed, _ := json.Marshal(RestoreRequest{Snapshot: snap, DryRun: false, Confirmed: false})
	unconfReq := withAuthContext(httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantID.String()+"/backup/restore", bytes.NewReader(bodyUnconfirmed)), tenantID)
	unconfRec := httptest.NewRecorder()
	h.HandleRestore(unconfRec, unconfReq)
	if unconfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without confirmed=true, got %d: %s", unconfRec.Code, unconfRec.Body.String())
	}

	// 4. Dry-run restore succeeds without confirmation and records validation audit.
	bodyDry, _ := json.Marshal(RestoreRequest{Snapshot: snap, DryRun: true, Confirmed: false})
	dryReq := withAuthContext(httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantID.String()+"/backup/restore", bytes.NewReader(bodyDry)), tenantID)
	dryRec := httptest.NewRecorder()
	h.HandleRestore(dryRec, dryReq)
	if dryRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on dry-run restore, got %d: %s", dryRec.Code, dryRec.Body.String())
	}
	if !repo.lastDry {
		t.Fatalf("expected repository to receive dryRun=true")
	}

	// 5. Confirmed restore succeeds and records backup.restored audit.
	bodyConfirmed, _ := json.Marshal(RestoreRequest{Snapshot: snap, DryRun: false, Confirmed: true})
	confReq := withAuthContext(httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantID.String()+"/backup/restore", bytes.NewReader(bodyConfirmed)), tenantID)
	confRec := httptest.NewRecorder()
	h.HandleRestore(confRec, confReq)
	if confRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirmed restore, got %d: %s", confRec.Code, confRec.Body.String())
	}
	if len(aud.actions) != 3 || aud.actions[0] != "backup.exported" || aud.actions[1] != "backup.restore_validated" || aud.actions[2] != "backup.restored" {
		t.Fatalf("unexpected audit trail: %v", aud.actions)
	}
}
