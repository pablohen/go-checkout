package httpapi

// Request and response bodies for JSON APIs (also used by Swagger).

type CreateRequest struct {
	Description     string `json:"description" example:"Office supplies"`
	TransactionDate string `json:"transaction_date" example:"2024-03-15"`
	AmountUSD       string `json:"amount_usd" example:"100.00"`
}

type CreateResponse struct {
	ID     string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Status string `json:"status" example:"pending"`
}

type GetTransactionResponse struct {
	ID              string `json:"id"`
	Description     string `json:"description"`
	TransactionDate string `json:"transaction_date"`
	AmountUSD       string `json:"amount_usd"`
	ExchangeRate    string `json:"exchange_rate"`
	ConvertedAmount string `json:"converted_amount"`
	Currency        string `json:"currency"`
	RateRecordDate  string `json:"rate_record_date,omitempty"`
}

// TransactionSummary is a stored transaction without FX conversion.
type TransactionSummary struct {
	ID              string `json:"id"`
	Description     string `json:"description"`
	TransactionDate string `json:"transaction_date"`
	AmountUSD       string `json:"amount_usd"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
}

// ListTransactionsResponse lists transactions with pagination metadata.
type ListTransactionsResponse struct {
	Transactions []TransactionSummary `json:"transactions"`
	Total        int64                `json:"total"`
	Limit        int32                `json:"limit"`
	Offset       int32                `json:"offset"`
}

// ErrorResponse is the standard error JSON shape: {"error":"..."}.
type ErrorResponse struct {
	Error string `json:"error"`
}
