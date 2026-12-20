package database

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestWithTenantTx_RejectsNilTenantID(t *testing.T) {
	t.Parallel()
	err := WithTenantTx(context.Background(), nil, uuid.Nil, func(_ context.Context, _ pgx.Tx) error {
		return nil
	})
	if !errors.Is(err, ErrInvalidTenantScope) {
		t.Fatalf("expected ErrInvalidTenantScope, got %v", err)
	}
}

