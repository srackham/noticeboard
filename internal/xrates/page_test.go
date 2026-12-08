package xrates

import (
	"context"
	"testing"

	"noticeboard/internal/settings"
)

func pageSettings(base, codes string) settings.Settings {
	return settings.Settings{BaseCurrency: base, CurrencyCodes: codes}
}

func TestDisplayPageCalculatesBothColumns(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	rates := map[string]float64{
		"USD": 1,
		"AUD": 0.9,
		"CNY": 0.2,
		"EUR": 0.5,
		"JPY": 0.01,
		"NZD": 1.5,
	}
	if err := Replace(ctx, sqlDB, defaultUpdatedAt(), rates,
		[]string{"USD", "AUD", "CNY", "EUR", "JPY"}, "NZD"); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	display, err := DisplayPage(ctx, sqlDB, pageSettings("NZD", "USD,AUD,CNY,EUR,JPY"))
	if err != nil {
		t.Fatalf("DisplayPage: %v", err)
	}
	if display.BaseCurrency != "NZD" {
		t.Errorf("BaseCurrency = %q, want NZD", display.BaseCurrency)
	}
	want := []Row{
		{CurrencyCode: "USD", Rate: "0.6667", Value: "1.5000"},
		{CurrencyCode: "AUD", Rate: "0.6000", Value: "1.6667"},
		{CurrencyCode: "CNY", Rate: "0.1333", Value: "7.5000"},
		{CurrencyCode: "EUR", Rate: "0.3333", Value: "3.0000"},
		{CurrencyCode: "JPY", Rate: "0.0067", Value: "150.0000"},
	}
	if len(display.Rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(display.Rows), len(want))
	}
	for i := range want {
		if display.Rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, display.Rows[i], want[i])
		}
	}
}

func TestDisplayPageBaseCurrencyInList(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	rates := map[string]float64{"USD": 1, "AUD": 0.9}
	if err := Replace(ctx, sqlDB, defaultUpdatedAt(), rates, []string{"USD", "AUD"}, "USD"); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	display, err := DisplayPage(ctx, sqlDB, pageSettings("USD", "USD,AUD"))
	if err != nil {
		t.Fatalf("DisplayPage: %v", err)
	}
	want := []Row{
		{CurrencyCode: "USD", Rate: "1.0000", Value: "1.0000"},
		{CurrencyCode: "AUD", Rate: "0.9000", Value: "1.1111"},
	}
	if len(display.Rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v", display.Rows, want)
	}
	for i := range want {
		if display.Rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, display.Rows[i], want[i])
		}
	}
}

func TestDisplayPageMissingRates(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	rates := map[string]float64{"USD": 1, "NZD": 1.5}
	if err := Replace(ctx, sqlDB, defaultUpdatedAt(), rates, []string{"USD"}, "NZD"); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	display, err := DisplayPage(ctx, sqlDB, pageSettings("NZD", "USD,AUD"))
	if err != nil {
		t.Fatalf("DisplayPage: %v", err)
	}
	if len(display.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(display.Rows))
	}
	if display.Rows[0].CurrencyCode != "USD" || display.Rows[0].Rate != "0.6667" {
		t.Errorf("USD row = %+v", display.Rows[0])
	}
	if display.Rows[1].CurrencyCode != "AUD" || display.Rows[1].Rate != "—" || display.Rows[1].Value != "—" {
		t.Errorf("missing AUD row = %+v, want dashes", display.Rows[1])
	}
}

func TestDisplayPageEmpty(t *testing.T) {
	sqlDB := newTestDB(t)

	display, err := DisplayPage(context.Background(), sqlDB, pageSettings("NZD", "USD,AUD"))
	if err != nil {
		t.Fatalf("DisplayPage: %v", err)
	}
	if display.BaseCurrency != "NZD" || len(display.Rows) != 0 {
		t.Errorf("DisplayPage = %+v, want NZD and no rows", display)
	}
}

func TestDisplayPageMissingBase(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	if err := Create(ctx, sqlDB, Values{
		UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 0.9, CurrencyCode: "AUD",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	display, err := DisplayPage(ctx, sqlDB, pageSettings("NZD", "AUD"))
	if err != nil {
		t.Fatalf("DisplayPage: %v", err)
	}
	if len(display.Rows) != 1 || display.Rows[0].Rate != "—" || display.Rows[0].Value != "—" {
		t.Errorf("row = %+v, want dashes when the base rate is missing", display.Rows)
	}
}
