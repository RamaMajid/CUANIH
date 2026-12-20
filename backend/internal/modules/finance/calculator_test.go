package finance

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestResolveDateRangeInTimezone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		fromDate     string
		toDate       string
		tz           string
		wantStartUTC string
		wantEndUTC   string
		wantErr      bool
	}{
		{
			name:         "Asia/Jakarta single day converts to exact UTC-7 half-open bounds",
			fromDate:     "2026-12-20",
			toDate:       "2026-12-20",
			tz:           "Asia/Jakarta",
			wantStartUTC: "2026-12-19T17:00:00Z",
			wantEndUTC:   "2026-12-20T17:00:00Z",
		},
		{
			name:         "Asia/Makassar multi-day converts to UTC-8 bounds",
			fromDate:     "2026-12-01",
			toDate:       "2026-12-31",
			tz:           "Asia/Makassar",
			wantStartUTC: "2026-11-30T16:00:00Z",
			wantEndUTC:   "2026-12-31T16:00:00Z",
		},
		{
			name:     "reversed date range rejected",
			fromDate: "2026-12-20",
			toDate:   "2026-12-19",
			tz:       "Asia/Jakarta",
			wantErr:  true,
		},
		{
			name:     "invalid timezone rejected",
			fromDate: "2026-12-20",
			toDate:   "2026-12-20",
			tz:       "Mars/Olympus",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveDateRangeInTimezone(tt.fromDate, tt.toDate, tt.tz)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.StartUTC.Format(time.RFC3339) != tt.wantStartUTC {
				t.Fatalf("start UTC = %s, want %s", got.StartUTC.Format(time.RFC3339), tt.wantStartUTC)
			}
			if got.EndUTC.Format(time.RFC3339) != tt.wantEndUTC {
				t.Fatalf("end UTC = %s, want %s", got.EndUTC.Format(time.RFC3339), tt.wantEndUTC)
			}
		})
	}
}

func TestComputeCashFlowSummary_DecimalPrecisionTimezoneAndReconciliation(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	cashAccID := uuid.New()
	bankAccID := uuid.New()
	usdAccID := uuid.New()
	salesCatID := uuid.New()
	rentCatID := uuid.New()

	// Business day 2026-12-20 in Asia/Jakarta is [2026-12-19T17:00:00Z, 2026-12-20T17:00:00Z).
	bounds, err := ResolveDateRangeInTimezone("2026-12-20", "2026-12-20", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("resolving bounds: %v", err)
	}

	summary, err := ComputeCashFlowSummary(CashFlowInput{
		TenantID:     tenantID,
		CurrencyCode: "IDR",
		Bounds:       bounds,
		Accounts: []Account{
			{ID: cashAccID, TenantID: tenantID, Name: "Kas Harian", AccountType: "cash", CurrencyCode: "IDR", OpeningBalance: "1000000.0000"},
			{ID: bankAccID, TenantID: tenantID, Name: "BCA Operasional", AccountType: "bank", CurrencyCode: "IDR", OpeningBalance: "5000000.0000"},
			{ID: usdAccID, TenantID: tenantID, Name: "USD Reserve", AccountType: "bank", CurrencyCode: "USD", OpeningBalance: "500.0000"},
		},
		Categories: []Category{
			{ID: salesCatID, TenantID: tenantID, Name: "Penjualan", CategoryType: "income"},
			{ID: rentCatID, TenantID: tenantID, Name: "Biaya Operasional", CategoryType: "expense"},
		},
		Transactions: []Transaction{
			// Prior transaction: 2026-12-19 23:59:59 +0700 == 2026-12-19T16:59:59Z -> affects opening_for_period, NOT period income!
			{
				ID: uuid.New(), TenantID: tenantID, AccountID: cashAccID, CategoryID: salesCatID,
				Direction: "income", Amount: "250000.1000", CurrencyCode: "IDR",
				OccurredAt: time.Date(2026, 12, 19, 16, 59, 59, 0, time.UTC),
			},
			// Period tx 1: 2026-12-20 00:00:00 +0700 == 2026-12-19T17:00:00Z -> INCLUDED in Dec 20
			{
				ID: uuid.New(), TenantID: tenantID, AccountID: cashAccID, CategoryID: salesCatID,
				Direction: "income", Amount: "0.1000", CurrencyCode: "IDR",
				OccurredAt: time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC),
			},
			// Period tx 2: 2026-12-20 23:59:59 +0700 == 2026-12-20T16:59:59Z -> INCLUDED in Dec 20 (0.1 + 0.2 = 0.3000 exact)
			{
				ID: uuid.New(), TenantID: tenantID, AccountID: bankAccID, CategoryID: salesCatID,
				Direction: "income", Amount: "0.2000", CurrencyCode: "IDR",
				OccurredAt: time.Date(2026, 12, 20, 16, 59, 59, 0, time.UTC),
			},
			// Period expense on bank account
			{
				ID: uuid.New(), TenantID: tenantID, AccountID: bankAccID, CategoryID: rentCatID,
				Direction: "expense", Amount: "125000.0500", CurrencyCode: "IDR",
				OccurredAt: time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC),
			},
			// Next business day: 2026-12-21 00:00:00 +0700 == 2026-12-20T17:00:00Z -> EXCLUDED from Dec 20
			{
				ID: uuid.New(), TenantID: tenantID, AccountID: cashAccID, CategoryID: salesCatID,
				Direction: "income", Amount: "999999.0000", CurrencyCode: "IDR",
				OccurredAt: time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC),
			},
		},
	})
	if err != nil {
		t.Fatalf("computing summary: %v", err)
	}

	if summary.TotalIncome != "0.3000" {
		t.Fatalf("total_income = %q, want 0.3000", summary.TotalIncome)
	}
	if summary.TotalExpense != "125000.0500" {
		t.Fatalf("total_expense = %q, want 125000.0500", summary.TotalExpense)
	}
	if summary.NetCashFlow != "-124999.7500" {
		t.Fatalf("net_cash_flow = %q, want -124999.7500", summary.NetCashFlow)
	}
	if summary.TransactionCount != 3 {
		t.Fatalf("transaction_count = %d, want 3", summary.TransactionCount)
	}
	if !summary.Reconciliation.Balanced || summary.Reconciliation.Discrepancy != "0.0000" {
		t.Fatalf("expected balanced reconciliation, got %+v", summary.Reconciliation)
	}
	// Total opening for period = (1000000 + 250000.1000) + 5000000 = 6250000.1000
	if summary.Reconciliation.TotalOpeningForPeriod != "6250000.1000" {
		t.Fatalf("total_opening_for_period = %q, want 6250000.1000", summary.Reconciliation.TotalOpeningForPeriod)
	}
	// Total closing = 6250000.1000 - 124999.7500 = 6125000.3500
	if summary.Reconciliation.TotalClosingBalance != "6125000.3500" {
		t.Fatalf("total_closing_balance = %q, want 6125000.3500", summary.Reconciliation.TotalClosingBalance)
	}
	if summary.Reconciliation.ExcludedNonMatchingCount != 1 {
		t.Fatalf("excluded non-matching currency accounts = %d, want 1", summary.Reconciliation.ExcludedNonMatchingCount)
	}
	if len(summary.MetricDefinitions) < 4 {
		t.Fatalf("expected explicit metric_definitions for AI/frontend provenance, got %d", len(summary.MetricDefinitions))
	}
}
