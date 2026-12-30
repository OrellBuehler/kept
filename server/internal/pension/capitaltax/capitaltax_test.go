package capitaltax

import (
	"math"
	"testing"
)

// Published taxes of a single person without church tax in the main town, for
// 250'000, 500'000 and 1'000'000 francs; 0 where nothing is published for 2026.
// docs/pension.md names the sources.
var published = map[string][3]int64{
	"AG": {17_188, 39_899, 85_233},
	"AI": {11_501, 25_701, 0},
	"AR": {22_401, 49_545, 0},
	"BE": {16_323, 41_259, 0},
	"BL": {12_151, 33_601, 95_600},
	"BS": {20_651, 47_251, 99_750},
	"FR": {17_401, 46_501, 0},
	"GE": {15_551, 37_051, 81_069},
	"GL": {15_971, 34_641, 0},
	"GR": {10_651, 28_501, 0},
	"JU": {21_395, 48_182, 0},
	"NE": {19_562, 42_276, 0},
	"NW": {12_426, 27_551, 0},
	"OW": {16_699, 36_097, 0},
	"SG": {17_266, 37_231, 76_460},
	"SH": {11_771, 26_242, 0},
	"SO": {17_699, 38_851, 0},
	"SZ": {12_041, 31_876, 65_750},
	"TG": {18_961, 40_621, 83_240},
	"TI": {13_551, 35_491, 80_900},
	"UR": {13_163, 29_026, 0},
	"VD": {17_361, 41_946, 0},
	"VS": {15_325, 43_925, 103_000},
	"ZG": {11_253, 28_253, 61_552},
	"ZH": {14_601, 35_068, 109_542},
}

func TestPublishedTaxes(t *testing.T) {
	for code, taxes := range published {
		// Nidwalden: the published taxes take 2.30 for Stans, the official table says 2.35.
		tolerance := 6.0
		if code == "NW" {
			tolerance = 175
		}
		for i, francs := range []int64{250_000, 500_000, 1_000_000} {
			got := float64(Of(francs*100, code, false).Total()) / 100
			if want := float64(taxes[i]); want > 0 && math.Abs(got-want) > tolerance {
				t.Errorf("%s %d: %.0f, published %.0f", code, francs, got, want)
			}
		}
	}
}

func TestFederalTax(t *testing.T) {
	for _, c := range []struct {
		francs          int64
		single, married int64
	}{
		{10_000, 0, 0},
		{100_000, 53_687, 36_320},
		{250_000, 390_067, 367_600},
		{500_000, 1_050_067, 1_017_600},
		{1_000_000, 2_300_000, 2_300_000},
	} {
		// The law rounds its steps to five centimes.
		if got := Of(c.francs*100, "ZH", false).Federal; got < c.single-5 || got > c.single+5 {
			t.Errorf("single %d: %d, want %d", c.francs, got, c.single)
		}
		if got := Of(c.francs*100, "ZH", true).Federal; got != c.married {
			t.Errorf("married %d: %d, want %d", c.francs, got, c.married)
		}
	}
}

// Worked out by hand from the laws.
func TestMarried(t *testing.T) {
	for _, c := range []struct {
		canton string
		francs int64
		want   int64
	}{
		// The married tariff takes 1'947 of 60'000, which is 3.245%, times 2.14.
		{"ZH", 1_200_000, 8_333_160},
		// 490'000 after the allowance: 5'000 + 290'000 * 5%, times 1.8.
		{"FR", 500_000, 3_510_000},
		// The rate at 1/15 of the half is nil, so the least of 1.5% applies.
		{"GR", 300_000, 810_000},
		// 56'700 * 0.9% + 56'700 * 1.1% + 86'600 * 1.3%, times 4.75.
		{"JU", 200_000, 1_073_405},
		// 4% each at most, less 2 percent of it.
		{"VS", 1_000_000, 7_840_000},
		{"TG", 100_000, 502_000},
	} {
		if got := Of(c.francs*100, c.canton, true).Cantonal; got != c.want {
			t.Errorf("%s %d: %d, want %d", c.canton, c.francs, got, c.want)
		}
	}
}

func TestEveryCanton(t *testing.T) {
	if len(Cantons) != 26 || len(cantonal) != 26 {
		t.Fatalf("%d cantons, %d with rates", len(Cantons), len(cantonal))
	}
	for _, c := range Cantons {
		code := c.Code
		if len(cantonal[code]) == 0 {
			t.Errorf("%s has no rates", code)
		}
		if tax := Of(0, code, false); tax.Total() != 0 {
			t.Errorf("%s taxes nothing with %d", code, tax.Total())
		}
		var before int64
		for francs := int64(10_000); francs <= 5_000_000; francs += 10_000 {
			single, married := Of(francs*100, code, false).Total(), Of(francs*100, code, true).Total()
			if single < before {
				t.Errorf("%s: %d is taxed less than a smaller payout", code, francs)
			}
			if married > single {
				t.Errorf("%s: %d is taxed more for a couple: %d, single %d", code, francs, married, single)
			}
			if share := float64(single) / float64(francs*100); share > 0.25 {
				t.Errorf("%s: %d is taxed with %.3f", code, francs, share)
			}
			before = single
		}
	}
}

func TestSmallPayoutsAreExempt(t *testing.T) {
	for code, francs := range map[string]int64{"BE": 5_299, "FR": 9_999, "GR": 6_199} {
		if got := Of(francs*100, code, false).Cantonal; got != 0 {
			t.Errorf("%s: %d", code, got)
		}
	}
}
