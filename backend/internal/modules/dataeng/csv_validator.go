package dataeng

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// CSVValidationResult holds deterministic row-level validation output for one CSV payload.
type CSVValidationResult struct {
	ContentSHA256   string
	TotalRows       int
	ValidRows       int
	ErrorRows       int
	DuplicateCount  int
	MaxDateGapDays  int
	ObservedDays    int
	Errors          []ImportRowError
	SummaryMetadata map[string]any
}

// NormalizeAndHashCSV normalizes line endings to LF and computes a SHA-256 hex digest.
func NormalizeAndHashCSV(raw string) (string, string) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	normalized = strings.TrimSpace(normalized)
	sum := sha256.Sum256([]byte(normalized))
	return normalized, hex.EncodeToString(sum[:])
}

// ValidateCSV parses and validates CSV content for a given entity type with bounded row cap.
func ValidateCSV(tenantID, importID uuid.UUID, entityType, rawCSV string) (CSVValidationResult, error) {
	normalized, hash := NormalizeAndHashCSV(rawCSV)
	if normalized == "" {
		return CSVValidationResult{}, &ValidationError{Field: "csv_content", Reason: "must not be empty"}
	}

	reader := csv.NewReader(strings.NewReader(normalized))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	headersRaw, err := reader.Read()
	if err != nil {
		return CSVValidationResult{}, &ValidationError{Field: "csv_content", Reason: "failed to parse CSV header row"}
	}

	colIdx := make(map[string]int, len(headersRaw))
	for i, h := range headersRaw {
		key := strings.ToLower(strings.TrimSpace(h))
		if key != "" {
			colIdx[key] = i
		}
	}

	requiredCols := requiredColumnsForEntity(entityType)
	var missingCols []string
	for _, col := range requiredCols {
		if _, ok := colIdx[col]; !ok {
			missingCols = append(missingCols, col)
		}
	}
	if len(missingCols) > 0 {
		return CSVValidationResult{}, &ValidationError{
			Field:  "csv_content",
			Reason: fmt.Sprintf("missing required CSV header columns: %s", strings.Join(missingCols, ", ")),
		}
	}

	res := CSVValidationResult{
		ContentSHA256: hash,
		Errors:        make([]ImportRowError, 0),
	}

	seenKeys := make(map[string]int)
	observedDateSet := make(map[string]struct{})
	rowNumber := 1 // header is line 1; first data row is line 2

	for {
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		rowNumber++
		if res.TotalRows >= MaxCSVRows {
			return CSVValidationResult{}, &ValidationError{
				Field:  "csv_content",
				Reason: fmt.Sprintf("exceeds maximum allowed batch size of %d rows", MaxCSVRows),
			}
		}
		res.TotalRows++

		if readErr != nil {
			res.ErrorRows++
			res.Errors = append(res.Errors, ImportRowError{
				ID:         uuid.New(),
				TenantID:   tenantID,
				ImportID:   importID,
				RowNumber:  rowNumber,
				ErrorCode:  "MALFORMED_CSV_ROW",
				FieldName:  "",
				Message:    "row could not be parsed as valid CSV",
				RawExcerpt: map[string]any{"parse_error": readErr.Error()},
			})
			continue
		}

		cell := func(name string) string {
			idx, ok := colIdx[name]
			if !ok || idx >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[idx])
		}

		rowErrs, dateKey, dupKey := validateEntityRow(entityType, cell)
		if dupKey != "" {
			if prevRow, exists := seenKeys[dupKey]; exists {
				res.DuplicateCount++
				rowErrs = append(rowErrs, rowIssue{
					code:  "DUPLICATE_ROW",
					field: dupKeyFieldForEntity(entityType),
					msg:   fmt.Sprintf("duplicate key %q already appeared on row %d", dupKey, prevRow),
				})
			} else {
				seenKeys[dupKey] = rowNumber
			}
		}

		if len(rowErrs) > 0 {
			res.ErrorRows++
			excerpt := buildRowExcerpt(headersRaw, record)
			for _, issue := range rowErrs {
				res.Errors = append(res.Errors, ImportRowError{
					ID:         uuid.New(),
					TenantID:   tenantID,
					ImportID:   importID,
					RowNumber:  rowNumber,
					ErrorCode:  issue.code,
					FieldName:  issue.field,
					Message:    issue.msg,
					RawExcerpt: excerpt,
				})
			}
			continue
		}

		res.ValidRows++
		if dateKey != "" {
			observedDateSet[dateKey] = struct{}{}
		}
	}

	res.ObservedDays = len(observedDateSet)
	res.MaxDateGapDays = computeMaxDateGap(observedDateSet)
	res.SummaryMetadata = map[string]any{
		"total_rows":        res.TotalRows,
		"valid_rows":        res.ValidRows,
		"error_rows":        res.ErrorRows,
		"duplicate_rows":    res.DuplicateCount,
		"observed_days":     res.ObservedDays,
		"max_date_gap_days": res.MaxDateGapDays,
	}

	return res, nil
}

type rowIssue struct {
	code  string
	field string
	msg   string
}

func requiredColumnsForEntity(entityType string) []string {
	switch entityType {
	case "products":
		return []string{"name", "kind", "default_price"}
	case "sales", "purchases":
		return []string{"occurred_at", "quantity", "unit_amount"}
	case "financial_transactions":
		return []string{"occurred_at", "direction", "amount", "currency_code"}
	default:
		return nil
	}
}

func dupKeyFieldForEntity(entityType string) string {
	if entityType == "products" {
		return "sku"
	}
	return "external_id"
}

func validateEntityRow(entityType string, cell func(string) string) ([]rowIssue, string, string) {
	var issues []rowIssue
	var dateKey string
	var dupKey string

	switch entityType {
	case "products":
		if cell("name") == "" {
			issues = append(issues, rowIssue{code: "REQUIRED_FIELD", field: "name", msg: "name is required"})
		}
		kind := strings.ToLower(cell("kind"))
		if kind != "product" && kind != "service" {
			issues = append(issues, rowIssue{code: "INVALID_ENUM", field: "kind", msg: "kind must be 'product' or 'service'"})
		}
		if d, ok := parseDecimalCell(cell("default_price")); !ok || d.IsNegative() {
			issues = append(issues, rowIssue{code: "INVALID_DECIMAL", field: "default_price", msg: "default_price must be a non-negative decimal with at most 4 decimal places"})
		}
		if sku := cell("sku"); sku != "" {
			dupKey = strings.ToLower(sku)
		}

	case "sales", "purchases":
		if ts, ok := parseDateOrTimestamp(cell("occurred_at")); !ok {
			issues = append(issues, rowIssue{code: "INVALID_TIMESTAMP", field: "occurred_at", msg: "occurred_at must be RFC3339 or YYYY-MM-DD"})
		} else {
			dateKey = ts.UTC().Format("2006-01-02")
		}
		if q, ok := parseDecimalCell(cell("quantity")); !ok || !q.IsPositive() {
			issues = append(issues, rowIssue{code: "INVALID_QUANTITY", field: "quantity", msg: "quantity must be a positive decimal"})
		}
		if p, ok := parseDecimalCell(cell("unit_amount")); !ok || p.IsNegative() {
			issues = append(issues, rowIssue{code: "INVALID_DECIMAL", field: "unit_amount", msg: "unit_amount must be a non-negative decimal"})
		}
		if ext := cell("external_id"); ext != "" {
			dupKey = ext
		}

	case "financial_transactions":
		if ts, ok := parseDateOrTimestamp(cell("occurred_at")); !ok {
			issues = append(issues, rowIssue{code: "INVALID_TIMESTAMP", field: "occurred_at", msg: "occurred_at must be RFC3339 or YYYY-MM-DD"})
		} else {
			dateKey = ts.UTC().Format("2006-01-02")
		}
		dir := strings.ToLower(cell("direction"))
		if dir != "income" && dir != "expense" {
			issues = append(issues, rowIssue{code: "INVALID_ENUM", field: "direction", msg: "direction must be 'income' or 'expense'"})
		}
		if a, ok := parseDecimalCell(cell("amount")); !ok || !a.IsPositive() {
			issues = append(issues, rowIssue{code: "INVALID_AMOUNT", field: "amount", msg: "amount must be a positive decimal"})
		}
		if len(cell("currency_code")) != 3 {
			issues = append(issues, rowIssue{code: "INVALID_CURRENCY", field: "currency_code", msg: "currency_code must be a 3-letter ISO code"})
		}
		if ext := cell("external_id"); ext != "" {
			dupKey = ext
		}
	}

	return issues, dateKey, dupKey
}

func parseDecimalCell(raw string) (decimal.Decimal, bool) {
	if raw == "" {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(raw)
	if err != nil || -d.Exponent() > MaxDecimalScale {
		return decimal.Zero, false
	}
	return d, true
}

func parseDateOrTimestamp(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return ts, true
	}
	if ts, err := time.Parse("2006-01-02", raw); err == nil {
		return ts, true
	}
	return time.Time{}, false
}

func computeMaxDateGap(dateSet map[string]struct{}) int {
	if len(dateSet) < 2 {
		return 0
	}
	dates := make([]time.Time, 0, len(dateSet))
	for s := range dateSet {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			dates = append(dates, t)
		}
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	maxGap := 0
	for i := 1; i < len(dates); i++ {
		diffDays := int(dates[i].Sub(dates[i-1]).Hours()/24) - 1
		if diffDays > maxGap {
			maxGap = diffDays
		}
	}
	return maxGap
}

func buildRowExcerpt(headers, record []string) map[string]any {
	out := make(map[string]any, len(headers))
	for i, h := range headers {
		key := strings.ToLower(strings.TrimSpace(h))
		if key == "" {
			continue
		}
		if i < len(record) {
			val := strings.TrimSpace(record[i])
			if len(val) > 120 {
				val = val[:120]
			}
			out[key] = val
		}
	}
	return out
}
