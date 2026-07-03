package api

import (
	"math/big"
	"testing"

	"github.com/contract-to-cash/core/domain/shared"
)

func TestFormatRat(t *testing.T) {
	tests := []struct {
		name string
		in   *big.Rat
		want string
	}{
		{"integer", big.NewRat(990, 1), "990"},
		{"zero", big.NewRat(0, 1), "0"},
		{"negative integer", big.NewRat(-500, 1), "-500"},
		{"decimal", big.NewRat(1999, 100), "19.99"},
		{"trailing zeros trimmed", big.NewRat(105, 10), "10.5"},
		{"repeating decimal rounded to 4 places", big.NewRat(1000, 3), "333.3333"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatRat(tt.in); got != tt.want {
				t.Errorf("formatRat(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestMoneyJSON(t *testing.T) {
	m := toMoney(shared.NewMoney(big.NewRat(990, 1), shared.CurrencyJPY))
	if m.Amount != "990" || m.Currency != "JPY" {
		t.Errorf("toMoney = %+v, want {990 JPY}", m)
	}
}
