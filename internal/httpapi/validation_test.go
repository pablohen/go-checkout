package httpapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateDescription(t *testing.T) {
	require.NoError(t, ValidateDescription("ok"))
	require.Error(t, ValidateDescription(""))
	require.Error(t, ValidateDescription(string(make([]rune, 51))))
}

func TestParseTransactionDate(t *testing.T) {
	d, err := ParseTransactionDate("2024-06-01")
	require.NoError(t, err)
	require.Equal(t, 2024, d.Year())
	require.Equal(t, 6, int(d.Month()))

	_, err = ParseTransactionDate("not-a-date")
	require.Error(t, err)
}

func TestParsePositiveUSDAmount(t *testing.T) {
	a, err := ParsePositiveUSDAmount("10.125")
	require.NoError(t, err)
	require.Equal(t, "10.13", a.StringFixed(2))

	_, err = ParsePositiveUSDAmount("-1")
	require.Error(t, err)

	_, err = ParsePositiveUSDAmount("0")
	require.Error(t, err)
}
