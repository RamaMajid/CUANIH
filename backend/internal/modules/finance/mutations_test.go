package finance

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type fakeFinMutRepo struct {
	alreadyReversed bool
}

func (f *fakeFinMutRepo) UpdateAccount(_ context.Context, tenantID, accountID uuid.UUID, in UpdateAccountInput) (Account, error) {
	st := "active"
	if in.Status != nil {
		st = *in.Status
	}
	return Account{ID: accountID, TenantID: tenantID, Name: "Updated Account", Status: st}, nil
}

func (f *fakeFinMutRepo) ReverseTransaction(_ context.Context, tenantID, txID uuid.UUID, actorUserID, _ string) (Transaction, error) {
	if f.alreadyReversed {
		return Transaction{}, ErrAlreadyReversed
	}
	return Transaction{
		ID:          uuid.New(),
		TenantID:    tenantID,
		Direction:   "expense",
		Amount:      "100000.0000",
		ReferenceID: "reversal:" + txID.String(),
		Description: "Reversal: Duplicate entry",
		CreatedBy:   actorUserID,
	}, nil
}

func TestFinanceMutationHandler_ReverseAndPreventDoubleReversal(t *testing.T) {
	tenantID := uuid.New()
	txID := uuid.New()

	withCtx := func(r *http.Request) *http.Request {
		ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: "u-1"})
		ctx = tenancy.WithTenantContext(ctx, tenancy.TenantContext{TenantID: tenantID, Role: "owner", Permissions: []string{"finance:write"}})
		r.SetPathValue("transaction_id", txID.String())
		return r.WithContext(ctx)
	}

	// First reversal returns 201
	hOk := NewMutationHandler(&fakeFinMutRepo{}, nil, nil)
	req1 := withCtx(httptest.NewRequest(http.MethodPost, "/reverse", bytes.NewBufferString(`{"reason":"entered twice"}`)))
	rec1 := httptest.NewRecorder()
	hOk.HandleReverseTransaction(rec1, req1)
	if rec1.Code != http.StatusCreated || !strings.Contains(rec1.Body.String(), "reversal:") {
		t.Fatalf("expected 201 reversal entry, got %d (%s)", rec1.Code, rec1.Body.String())
	}

	// Second reversal returns 409 ALREADY_REVERSED
	hDup := NewMutationHandler(&fakeFinMutRepo{alreadyReversed: true}, nil, nil)
	req2 := withCtx(httptest.NewRequest(http.MethodPost, "/reverse", bytes.NewBufferString(`{}`)))
	rec2 := httptest.NewRecorder()
	hDup.HandleReverseTransaction(rec2, req2)
	if rec2.Code != http.StatusConflict || !strings.Contains(rec2.Body.String(), "ALREADY_REVERSED") {
		t.Fatalf("expected 409 ALREADY_REVERSED, got %d (%s)", rec2.Code, rec2.Body.String())
	}
}

