package treasury

import (
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Row is one Treasury API data row (parsed).
type Row struct {
	CountryCurrencyDesc string
	ExchangeRate        decimal.Decimal
	RecordDate          time.Time
}

// PickLatestOnOrBefore selects the latest record_date that is <= purchaseDate and >= windowStart
// for the given currency label. ok is false if no row qualifies.
func PickLatestOnOrBefore(rows []Row, countryCurrencyDesc string, purchaseDate, windowStart time.Time) (RateResult, bool) {
	var zero RateResult
	purchaseDate = truncateToDate(purchaseDate)
	windowStart = truncateToDate(windowStart)

	target := strings.TrimSpace(countryCurrencyDesc)
	var cand []Row
	for _, r := range rows {
		if !strings.EqualFold(strings.TrimSpace(r.CountryCurrencyDesc), target) {
			continue
		}
		rd := truncateToDate(r.RecordDate)
		if rd.After(purchaseDate) || rd.Before(windowStart) {
			continue
		}
		if !r.ExchangeRate.IsPositive() {
			continue
		}
		cand = append(cand, r)
	}
	if len(cand) == 0 {
		return zero, false
	}
	sort.Slice(cand, func(i, j int) bool {
		return cand[i].RecordDate.After(cand[j].RecordDate)
	})
	best := cand[0]
	return RateResult{
		CountryCurrencyDesc: best.CountryCurrencyDesc,
		ExchangeRate:        best.ExchangeRate,
		RecordDate:          truncateToDate(best.RecordDate),
	}, true
}
