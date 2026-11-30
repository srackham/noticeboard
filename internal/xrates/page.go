package xrates

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"noticeboard/internal/settings"
)

// Row is one displayed currency.
type Row struct {
	CurrencyCode string
	Rate         string // one unit of the base currency in this currency
	Value        string // one unit of this currency in the base currency
}

// Display is the data for the public exchange rates page.
type Display struct {
	BaseCurrency string
	Rows         []Row
}

// DisplayPage builds the rates table in the configured currency order.
func DisplayPage(ctx context.Context, db *sql.DB, st settings.Settings) (Display, error) {
	codes, err := st.CurrencyCodeList()
	if err != nil {
		return Display{}, err
	}
	rates, err := AllRates(ctx, db)
	if err != nil {
		return Display{}, err
	}

	base := strings.ToUpper(strings.TrimSpace(st.BaseCurrency))
	if len(rates) == 0 {
		return Display{BaseCurrency: base}, nil
	}

	baseRate, hasBase := rates[base]
	rows := make([]Row, 0, len(codes))
	for _, code := range codes {
		row := Row{CurrencyCode: code, Rate: "—", Value: "—"}
		switch r, ok := rates[code]; {
		case code == base:
			row.Rate = formatAmount(1)
			row.Value = formatAmount(1)
		case ok && hasBase && baseRate.Rate > 0 && r.Rate > 0:
			row.Rate = formatAmount(r.Rate / baseRate.Rate)
			row.Value = formatAmount(baseRate.Rate / r.Rate)
		}
		rows = append(rows, row)
	}
	return Display{BaseCurrency: base, Rows: rows}, nil
}

// formatAmount formats a displayed rate to four decimal places.
func formatAmount(v float64) string {
	return strconv.FormatFloat(v, 'f', 4, 64)
}
