package main

import (
	"image/color"
	"image/png"
	"testing"
	"time"
)

func TestRenderBatchTable(t *testing.T) {
	remaining := 15
	rows := batchResultRows(Brand{Name: "Christian Dior"}, "5C39", BatchResult{
		ProductionDate:  "Март 2025",
		ExpiryDate:      "Март 2028",
		ExpiryDateISO:   "2028-03-01",
		RemainingMonths: &remaining,
		ShelfLifeMonths: 36,
		PAOMonths:       24,
	}, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	if len(rows) != 7 || rows[0] != (tableRow{"Бренд", "Christian Dior"}) ||
		rows[1] != (tableRow{"Батч-код", "5C39"}) || rows[2].value != "Март 2025" || rows[5].value != "24 мес" ||
		rows[6] != (tableRow{"До конца срока", "15 мес"}) {
		t.Fatalf("unexpected rows: %+v", rows)
	}

	data, err := renderBatchTable(rows, "15 мес")
	if err != nil {
		t.Fatal(err)
	}
	table, err := png.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if table.Bounds().Dx() < table.Bounds().Dy() || table.Bounds().Dy() != 692 {
		t.Fatalf("unexpected table bounds: %v", table.Bounds())
	}
	if got := table.At(0, 72); got != (color.RGBA{R: 32, G: 46, B: 61, A: 255}) {
		t.Errorf("unexpected header color: %v", got)
	}
	if got := table.At(0, table.Bounds().Max.Y-125); got != (color.RGBA{R: 202, G: 235, B: 221, A: 255}) {
		t.Errorf("unexpected remaining shelf life background: %v", got)
	}
}

func TestRemainingShelfLife(t *testing.T) {
	today := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	zero, negative := 0, -1
	tests := []struct {
		result BatchResult
		want   string
	}{
		{BatchResult{ExpiryDateISO: "2026-12-01", RemainingMonths: &zero}, "Срок истёк"},
		{BatchResult{Status: "NEAR_EXPIRY", DatePrecision: "month", ExpiryDateISO: "2026-12-01", RemainingMonths: &zero}, "В этом месяце"},
		{BatchResult{DatePrecision: "month", ExpiryDateISO: "2026-11-01", RemainingMonths: &zero}, "Срок истёк"},
		{BatchResult{Status: "EXPIRED", DatePrecision: "month", ExpiryDateISO: "2026-12-01"}, "Срок истёк"},
		{BatchResult{ExpiryDateISO: "2026-12-20", RemainingMonths: &zero}, "Менее месяца"},
		{BatchResult{RemainingMonths: &negative}, "Срок истёк"},
		{BatchResult{}, ""},
	}
	for _, test := range tests {
		if got := remainingShelfLife(test.result, today); got != test.want {
			t.Errorf("remainingShelfLife(%+v) = %q, want %q", test.result, got, test.want)
		}
	}
}

func TestRenderExpiredShelfLife(t *testing.T) {
	data, err := renderBatchTable([]tableRow{{remainingShelfLifeLabel, expiredShelfLifeText}}, expiredShelfLifeText)
	if err != nil {
		t.Fatal(err)
	}
	table, err := png.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := table.At(0, table.Bounds().Max.Y-125); got != (color.RGBA{R: 250, G: 218, B: 218, A: 255}) {
		t.Errorf("unexpected expired shelf life background: %v", got)
	}
}

func TestBatchCatPath(t *testing.T) {
	for remaining, want := range map[string]string{
		"":                   "assets/cat-unknown.png",
		expiredShelfLifeText: "assets/cat-expired.png",
		expiryThisMonthText:  "assets/cat-near-expiry.png",
		expiryUnderMonthText: "assets/cat-near-expiry.png",
		"1 мес":              "assets/cat-near-expiry.png",
		"2 мес":              "assets/cat-near-expiry.png",
		"3 мес":              "assets/cat-valid.png",
		"15 мес":             "assets/cat-valid.png",
	} {
		if got := batchCatPath(remaining); got != want {
			t.Errorf("batchCatPath(%q) = %q, want %q", remaining, got, want)
		}
		if _, err := batchCatAssets.ReadFile(want); err != nil {
			t.Error(err)
		}
	}
}

func TestRenderNearExpiry(t *testing.T) {
	data, err := renderBatchTable([]tableRow{{remainingShelfLifeLabel, expiryThisMonthText}}, expiryThisMonthText)
	if err != nil {
		t.Fatal(err)
	}
	table, err := png.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := table.At(0, table.Bounds().Max.Y-125); got != (color.RGBA{R: 255, G: 235, B: 171, A: 255}) {
		t.Errorf("unexpected near-expiry background: %v", got)
	}
}

func TestRenderBatchTableWrapsLongBrand(t *testing.T) {
	data, err := renderBatchTable([]tableRow{
		{"Бренд", "Очень длинное название бренда для проверки переноса"},
		{"Батч-код", "2C39"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	table, err := png.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if table.Bounds().Dx() > 720 || table.Bounds().Dy() <= 382 {
		t.Errorf("unexpected bounds for wrapped brand: %v", table.Bounds())
	}
}
