package httpapi

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

func ParseTransactionDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("empty date")
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid date format: use YYYY-MM-DD or RFC3339")
}

// ParsePositiveUSDAmount parses a positive decimal amount and rounds half-up to the cent.
func ParsePositiveUSDAmount(s string) (decimal.Decimal, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, fmt.Errorf("empty amount")
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, fmt.Errorf("invalid amount")
	}
	rounded := d.Round(2)
	if !rounded.IsPositive() {
		return decimal.Zero, fmt.Errorf("amount must be positive")
	}
	return rounded, nil
}

func ValidateDescription(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("description is required")
	}
	if len([]rune(s)) > 50 {
		return fmt.Errorf("description must not exceed 50 characters")
	}
	return nil
}
