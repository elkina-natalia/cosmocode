package main

import (
	"testing"
	"time"
)

func TestFindBrandMatch(t *testing.T) {
	chanel := Brand{ID: "chanel", Name: "Chanel"}
	brands := []Brand{{ID: "dior", Name: "Christian Dior"}, chanel}

	for _, text := range []string{"Chanel", "шанель"} {
		if got, found := findBrandMatch(text, brands); !found || got != chanel {
			t.Errorf("findBrandMatch(%q) = %v, %v; want Chanel", text, got, found)
		}
	}

	if _, found := findBrandMatch("5C39", brands); found {
		t.Error("batch code matched a brand")
	}

	brands = append(brands, Brand{ID: "other", Name: "Cha Nel"})
	if _, found := findBrandMatch("шанель", brands); found {
		t.Error("ambiguous transliteration matched a brand")
	}
}

func TestParseBatchQuery(t *testing.T) {
	dior := Brand{ID: "dior", Name: "Christian Dior"}
	chanel := Brand{ID: "chanel", Name: "Chanel"}
	brands := []Brand{dior, chanel}

	for _, test := range []struct {
		input string
		brand Brand
		code  string
	}{
		{"диор 2C39", dior, "2C39"},
		{" Christian  Dior	5C39 ", dior, "5C39"},
		{"шанель A25", chanel, "A25"},
		{"Christian Dior", Brand{}, ""},
		{"5C39", Brand{}, ""},
		{"неизвестный 2C39", Brand{}, ""},
	} {
		gotBrand, gotCode, found := parseBatchQuery(test.input, brands)
		if found != (test.code != "") || (found && (gotBrand != test.brand || gotCode != test.code)) {
			t.Errorf("parseBatchQuery(%q) = %v, %q, %v; want %v, %q", test.input, gotBrand, gotCode, found, test.brand, test.code)
		}
	}
}

func TestBatchRetryMessage(t *testing.T) {
	for delay, want := range map[time.Duration]string{
		0:                "Попробуй снова чуть позже",
		40 * time.Second: "Попробуй снова через 40 сек",
		time.Minute:      "Попробуй снова через 1 мин",
		61 * time.Second: "Попробуй снова через 1 мин 1 сек",
	} {
		if got := batchRetryMessage(delay); got != want {
			t.Errorf("batchRetryMessage(%s) = %q, want %q", delay, got, want)
		}
	}
}

func TestSuggestBatchBrands(t *testing.T) {
	brands := []Brand{
		{ID: "dior", Name: "Christian Dior"},
		{ID: "chanel", Name: "Chanel"},
		{ID: "brand-101", Name: "Brand 101"},
	}
	code, suggestions := suggestBatchBrands("диорр 2C39", brands)
	if code != "2C39" || len(suggestions) == 0 || suggestions[0].Brand != "Christian Dior" {
		t.Fatalf("got %q and %+v, want 2C39 and Christian Dior", code, suggestions)
	}
	for _, query := range []string{"Christian Dior", "Brand 101", "2C39"} {
		if _, suggestions := suggestBatchBrands(query, brands); len(suggestions) != 0 {
			t.Errorf("unexpected suggestions for %q: %+v", query, suggestions)
		}
	}
}
