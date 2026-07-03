package api

import (
	"math/big"
	"strings"

	"github.com/contract-to-cash/core/domain/shared"
)

// moneyDTO is the JSON representation of shared.Money. Amount is a decimal
// string (exact for integers, rounded to 4 places otherwise) — never a
// float, mirroring core's no-floating-point rule.
type moneyDTO struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

func toMoney(m shared.Money) moneyDTO {
	return moneyDTO{Amount: formatRat(m.Amount()), Currency: string(m.Currency())}
}

func formatRat(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	s := r.FloatString(4)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}
