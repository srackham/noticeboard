package xrates

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"

	"noticeboard/internal/localtime"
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
	UpdatedAt    string // the newest fetch time, formatted for display; empty if none
	Rows         []Row
}

// DisplayPage builds the rates table sorted by currency code.
func DisplayPage(ctx context.Context, db *sql.DB, st settings.Settings) (Display, error) {
	codes, err := st.CurrencyCodeList()
	if err != nil {
		return Display{}, err
	}
	slices.Sort(codes)
	rates, err := AllRates(ctx, db)
	if err != nil {
		return Display{}, err
	}

	base := strings.ToUpper(strings.TrimSpace(st.BaseCurrency))
	if len(rates) == 0 {
		return Display{BaseCurrency: base}, nil
	}

	loc, err := st.Location()
	if err != nil {
		return Display{}, err
	}
	var newest time.Time
	for _, r := range rates {
		if t, err := localtime.ParseIn(r.UpdatedAt, loc); err == nil && t.After(newest) {
			newest = t
		}
	}
	updatedAt := ""
	if !newest.IsZero() {
		updatedAt = localtime.FormatIn(newest, loc)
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
	return Display{BaseCurrency: base, UpdatedAt: updatedAt, Rows: rows}, nil
}

// formatAmount formats a displayed rate to four decimal places.
func formatAmount(v float64) string {
	return strconv.FormatFloat(v, 'f', 4, 64)
}
