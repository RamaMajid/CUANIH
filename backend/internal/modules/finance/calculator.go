package finance

import (
	"fmt"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// DateRangeBounds holds half-open UTC boundaries [StartUTC, EndUTC) derived from local business dates.
type DateRangeBounds struct {
	FromDate string
	ToDate   string
	Timezone string
	StartUTC time.Time
	EndUTC   time.Time
}

// ResolveDateRangeInTimezone converts inclusive YYYY-MM-DD local dates into half-open [StartUTC, EndUTC).
func ResolveDateRangeInTimezone(fromDate, toDate, tzName string) (DateRangeBounds, error) {
	tz := strings.TrimSpace(tzName)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return DateRangeBounds{}, &ValidationError{Field: "timezone", Reason: "must be a valid IANA timezone"}
	}

	fromParsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(fromDate), loc)
	if err != nil {
		return DateRangeBounds{}, &ValidationError{Field: "from", Reason: "must be a valid YYYY-MM-DD date"}
	}
	toParsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(toDate), loc)
	if err != nil {
		return DateRangeBounds{}, &ValidationError{Field: "to", Reason: "must be a valid YYYY-MM-DD date"}
	}
	if toParsed.Before(fromParsed) {
		return DateRangeBounds{}, &ValidationError{Field: "to", Reason: "must be on or after 'from' date"}
	}

	// Half-open [start, nextDayStart) guarantees every sub-second timestamp on toDate is included accurately across DST transitions.
	endLocal := toParsed.AddDate(0, 0, 1)

	return DateRangeBounds{
		FromDate: fromParsed.Format("2006-01-02"),
		ToDate:   toParsed.Format("2006-01-02"),
		Timezone: loc.String(),
		StartUTC: fromParsed.UTC(),
		EndUTC:   endLocal.UTC(),
	}, nil
}

// CashFlowInput supplies accounts, categories, and transactions up to EndUTC for deterministic computation.
type CashFlowInput struct {
	TenantID     uuid.UUID
	CurrencyCode string
	Bounds       DateRangeBounds
	Accounts     []Account
	Categories   []Category
	Transactions []Transaction
}

// ComputeCashFlowSummary computes deterministic decimal cash flow, category breakdown, and account reconciliation.
func ComputeCashFlowSummary(in CashFlowInput) (CashFlowSummary, error) {
	currency := strings.ToUpper(strings.TrimSpace(in.CurrencyCode))
	if currency == "" {
		currency = "IDR"
	}

	categoryByID := make(map[uuid.UUID]Category, len(in.Categories))
	for _, c := range in.Categories {
		categoryByID[c.ID] = c
	}

	type accAccum struct {
		account       Account
		opening       decimal.Decimal
		priorNet      decimal.Decimal
		periodIncome  decimal.Decimal
		periodExpense decimal.Decimal
	}
	accMap := make(map[uuid.UUID]*accAccum, len(in.Accounts))
	excludedAccounts := 0
	for _, a := range in.Accounts {
		if !strings.EqualFold(strings.TrimSpace(a.CurrencyCode), currency) {
			excludedAccounts++
			continue
		}
		ob, err := decimal.NewFromString(strings.TrimSpace(a.OpeningBalance))
		if err != nil {
			return CashFlowSummary{}, fmt.Errorf("parsing opening balance for account %s: %w", a.ID, err)
		}
		accMap[a.ID] = &accAccum{
			account:       a,
			opening:       ob,
			priorNet:      decimal.Zero,
			periodIncome:  decimal.Zero,
			periodExpense: decimal.Zero,
		}
	}

	type catAccum struct {
		id    uuid.UUID
		name  string
		ctype string
		total decimal.Decimal
		count int
	}
	catMap := make(map[uuid.UUID]*catAccum)

	totalIncome := decimal.Zero
	totalExpense := decimal.Zero
	periodTxCount := 0

	for _, tx := range in.Transactions {
		if !strings.EqualFold(strings.TrimSpace(tx.CurrencyCode), currency) {
			continue
		}
		ts := tx.OccurredAt.UTC()
		if !ts.Before(in.Bounds.EndUTC) {
			continue
		}

		amt, err := decimal.NewFromString(strings.TrimSpace(tx.Amount))
		if err != nil {
			return CashFlowSummary{}, fmt.Errorf("parsing transaction %s amount: %w", tx.ID, err)
		}
		acc := accMap[tx.AccountID]

		if ts.Before(in.Bounds.StartUTC) {
			if acc != nil {
				if tx.Direction == "income" {
					acc.priorNet = acc.priorNet.Add(amt)
				} else {
					acc.priorNet = acc.priorNet.Sub(amt)
				}
			}
			continue
		}

		// Inside [StartUTC, EndUTC)
		periodTxCount++
		if tx.Direction == "income" {
			totalIncome = totalIncome.Add(amt)
			if acc != nil {
				acc.periodIncome = acc.periodIncome.Add(amt)
			}
		} else {
			totalExpense = totalExpense.Add(amt)
			if acc != nil {
				acc.periodExpense = acc.periodExpense.Add(amt)
			}
		}

		ca, ok := catMap[tx.CategoryID]
		if !ok {
			catMeta := categoryByID[tx.CategoryID]
			name := catMeta.Name
			if name == "" {
				name = "Uncategorized"
			}
			ctype := catMeta.CategoryType
			if ctype == "" {
				ctype = tx.Direction
			}
			ca = &catAccum{id: tx.CategoryID, name: name, ctype: ctype, total: decimal.Zero}
			catMap[tx.CategoryID] = ca
		}
		ca.total = ca.total.Add(amt)
		ca.count++
	}

	netCashFlow := totalIncome.Sub(totalExpense)

	// Build deterministic sorted account reconciliations.
	recons := make([]AccountReconciliation, 0, len(accMap))
	sumAccountPeriodNet := decimal.Zero
	totalOpeningForPeriod := decimal.Zero
	totalClosingBalance := decimal.Zero

	for _, a := range accMap {
		openingForPeriod := a.opening.Add(a.priorNet)
		periodNet := a.periodIncome.Sub(a.periodExpense)
		closing := openingForPeriod.Add(periodNet)
		balanced := openingForPeriod.Add(a.periodIncome).Sub(a.periodExpense).Equal(closing)

		sumAccountPeriodNet = sumAccountPeriodNet.Add(periodNet)
		totalOpeningForPeriod = totalOpeningForPeriod.Add(openingForPeriod)
		totalClosingBalance = totalClosingBalance.Add(closing)

		recons = append(recons, AccountReconciliation{
			AccountID:        a.account.ID,
			AccountName:      a.account.Name,
			AccountType:      a.account.AccountType,
			CurrencyCode:     currency,
			OpeningForPeriod: FormatDecimal(openingForPeriod),
			PeriodIncome:     FormatDecimal(a.periodIncome),
			PeriodExpense:    FormatDecimal(a.periodExpense),
			PeriodNet:        FormatDecimal(periodNet),
			ClosingBalance:   FormatDecimal(closing),
			Balanced:         balanced,
		})
	}
	sort.Slice(recons, func(i, j int) bool {
		if recons[i].AccountName == recons[j].AccountName {
			return recons[i].AccountID.String() < recons[j].AccountID.String()
		}
		return recons[i].AccountName < recons[j].AccountName
	})

	byCategory := make([]CategoryTotal, 0, len(catMap))
	for _, c := range catMap {
		byCategory = append(byCategory, CategoryTotal{
			CategoryID:   c.id,
			CategoryName: c.name,
			CategoryType: c.ctype,
			TotalAmount:  FormatDecimal(c.total),
			TxCount:      c.count,
		})
	}
	sort.Slice(byCategory, func(i, j int) bool {
		if byCategory[i].CategoryType == byCategory[j].CategoryType {
			return byCategory[i].CategoryName < byCategory[j].CategoryName
		}
		return byCategory[i].CategoryType < byCategory[j].CategoryType
	})

	discrepancy := netCashFlow.Sub(sumAccountPeriodNet)
	allAccountsBalanced := true
	for _, ar := range recons {
		if !ar.Balanced {
			allAccountsBalanced = false
			break
		}
	}
	overallBalanced := allAccountsBalanced && discrepancy.IsZero() &&
		totalOpeningForPeriod.Add(netCashFlow).Equal(totalClosingBalance)

	return CashFlowSummary{
		TenantID:     in.TenantID,
		CurrencyCode: currency,
		Window: TimeWindow{
			FromDate:   in.Bounds.FromDate,
			ToDate:     in.Bounds.ToDate,
			Timezone:   in.Bounds.Timezone,
			StartUTC:   in.Bounds.StartUTC.Format(time.RFC3339),
			EndUTCExcl: in.Bounds.EndUTC.Format(time.RFC3339),
		},
		TotalIncome:      FormatDecimal(totalIncome),
		TotalExpense:     FormatDecimal(totalExpense),
		NetCashFlow:      FormatDecimal(netCashFlow),
		TransactionCount: periodTxCount,
		ByCategory:       byCategory,
		Reconciliation: ReconciliationSummary{
			Balanced:                 overallBalanced,
			SumAccountPeriodNet:      FormatDecimal(sumAccountPeriodNet),
			SummaryNetCashFlow:       FormatDecimal(netCashFlow),
			Discrepancy:              FormatDecimal(discrepancy),
			TotalOpeningForPeriod:    FormatDecimal(totalOpeningForPeriod),
			TotalClosingBalance:      FormatDecimal(totalClosingBalance),
			Accounts:                 recons,
			ExcludedNonMatchingCount: excludedAccounts,
		},
		MetricDefinitions: DefaultMetricDefinitions(currency, in.Bounds.Timezone),
	}, nil
}

// DefaultMetricDefinitions returns explicit, auditable definitions for Phase 4 finance metrics (FR-022).
func DefaultMetricDefinitions(currency, timezone string) []MetricDefinition {
	return []MetricDefinition{
		{
			Key:     "total_income",
			Label:   "Total Income",
			Formula: "SUM(amount) WHERE direction = 'income' AND occurred_at >= start_utc AND occurred_at < end_utc_exclusive",
			Unit:    currency,
			Rules:   fmt.Sprintf("Fixed-precision decimal NUMERIC(18,4); business-day bounds evaluated in %s and queried in UTC.", timezone),
		},
		{
			Key:     "total_expense",
			Label:   "Total Expense",
			Formula: "SUM(amount) WHERE direction = 'expense' AND occurred_at >= start_utc AND occurred_at < end_utc_exclusive",
			Unit:    currency,
			Rules:   fmt.Sprintf("Fixed-precision decimal NUMERIC(18,4); business-day bounds evaluated in %s and queried in UTC.", timezone),
		},
		{
			Key:     "net_cash_flow",
			Label:   "Net Cash Flow",
			Formula: "total_income - total_expense",
			Unit:    currency,
			Rules:   "Deterministic cash-basis net flow over the requested window in the tenant reporting currency.",
		},
		{
			Key:     "account_closing_balance",
			Label:   "Reconciled Account Closing Balance",
			Formula: "account.opening_balance + SUM(prior_income - prior_expense WHERE occurred_at < start_utc) + period_income - period_expense",
			Unit:    currency,
			Rules:   "Reconciles when SUM(account.period_net) == net_cash_flow and total_opening_for_period + net_cash_flow == total_closing_balance.",
		},
	}
}
