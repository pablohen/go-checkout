package treasury

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestPickLatestOnOrBefore(t *testing.T) {
	purchase := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	windowStart := purchase.AddDate(0, -6, 0)

	r1, err := decimal.NewFromString("1.35")
	require.NoError(t, err)
	r2, err := decimal.NewFromString("1.36")
	require.NoError(t, err)

	rows := []Row{
		{CountryCurrencyDesc: "Canada-Dollar", ExchangeRate: r1, RecordDate: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
		{CountryCurrencyDesc: "Canada-Dollar", ExchangeRate: r2, RecordDate: time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC)},
	}

	res, ok := PickLatestOnOrBefore(rows, "Canada-Dollar", purchase, windowStart)
	require.True(t, ok)
	require.True(t, res.ExchangeRate.Equal(r1))
	require.Equal(t, "2024-01-01", res.RecordDate.Format("2006-01-02"))

	// Rate only after purchase — no match
	rows2 := []Row{
		{CountryCurrencyDesc: "Canada-Dollar", ExchangeRate: r2, RecordDate: time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)},
	}
	_, ok = PickLatestOnOrBefore(rows2, "Canada-Dollar", purchase, windowStart)
	require.False(t, ok)
}

func TestConvertUSDToForeign(t *testing.T) {
	usd, err := decimal.NewFromString("100.00")
	require.NoError(t, err)
	rate, err := decimal.NewFromString("1.5")
	require.NoError(t, err)
	out := ConvertUSDToForeign(usd, rate)
	exp, err := decimal.NewFromString("150.00")
	require.NoError(t, err)
	require.True(t, out.Equal(exp))
}
