package treasury

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Client fetches Treasury Reporting Rates of Exchange (USD → foreign).
// Rates are expressed as foreign currency units per one U.S. dollar (Treasury dataset semantics).
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

type treasuryResponse struct {
	Data []struct {
		CountryCurrencyDesc string `json:"country_currency_desc"`
		ExchangeRate        string `json:"exchange_rate"`
		RecordDate          string `json:"record_date"`
	} `json:"data"`
}

// RateResult is the selected rate on or before purchaseDate within the lookback window.
type RateResult struct {
	CountryCurrencyDesc string
	ExchangeRate        decimal.Decimal
	RecordDate          time.Time
}

// LookupRate returns the latest record_date <= purchaseDate for the given Treasury currency label,
// with record_date >= purchaseDate - 6 months. If none exists, returns ok=false.
func (c *Client) LookupRate(ctx context.Context, countryCurrencyDesc string, purchaseDate time.Time) (RateResult, bool, error) {
	var zero RateResult
	purchaseDate = truncateToDate(purchaseDate)
	windowStart := purchaseDate.AddDate(0, -6, 0)

	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return zero, false, err
	}
	q := u.Query()
	q.Set("fields", "country_currency_desc,exchange_rate,record_date")
	filter := fmt.Sprintf(
		"record_date:gte:%s,record_date:lte:%s,country_currency_desc:eq:%s",
		windowStart.Format("2006-01-02"),
		purchaseDate.Format("2006-01-02"),
		countryCurrencyDesc,
	)
	q.Set("filter", filter)
	q.Set("sort", "-record_date")
	q.Set("page[size]", "100")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return zero, false, err
	}
	req.Header.Set("Accept", "application/json")

	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return zero, false, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, false, err
	}
	if resp.StatusCode != http.StatusOK {
		return zero, false, fmt.Errorf("treasury API: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tr treasuryResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return zero, false, err
	}

	var rows []Row
	for _, d := range tr.Data {
		rd, err := time.Parse("2006-01-02", d.RecordDate)
		if err != nil {
			continue
		}
		rate, err := decimal.NewFromString(strings.TrimSpace(d.ExchangeRate))
		if err != nil || !rate.IsPositive() {
			continue
		}
		rows = append(rows, Row{
			CountryCurrencyDesc: d.CountryCurrencyDesc,
			ExchangeRate:        rate,
			RecordDate:          rd,
		})
	}
	res, ok := PickLatestOnOrBefore(rows, countryCurrencyDesc, purchaseDate, windowStart)
	return res, ok, nil
}

func truncateToDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ConvertUSDToForeign returns amount in foreign currency: USD * (foreign per USD).
func ConvertUSDToForeign(usd decimal.Decimal, foreignPerUSD decimal.Decimal) decimal.Decimal {
	return usd.Mul(foreignPerUSD).Round(2)
}
