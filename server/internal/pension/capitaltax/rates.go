package capitaltax

// The rates of the tax year 2026. Sources, all of the Federal Tax Administration
// (ESTV): the cantonal sheets with the tariffs of the laws, "Kapitalleistungen
// aus Vorsorge" with the rule of each canton, and the tax multiples in the main
// towns. They are linked in docs/pension.md. The tariffs keep the form they have
// in the law: parts() for "the next … francs", upTo() for "up to … francs".

// One fifth of the ordinary tariff (DBG art. 36 and 38).
var federal = rule{
	single: upTo(band{15_200, 0}, band{33_200, 0.77}, band{43_500, 0.88}, band{58_000, 2.64}, band{76_200, 2.97},
		band{82_100, 5.94}, band{108_900, 6.6}, band{141_500, 8.8}, band{185_100, 11}, band{rest, 13.2}).wholeOver(793_900, 11.5),
	married: upTo(band{29_700, 0}, band{53_400, 1}, band{61_300, 2}, band{79_100, 3}, band{94_900, 4}, band{108_700, 5},
		band{120_600, 6}, band{130_500, 7}, band{138_400, 8}, band{144_300, 9}, band{148_300, 10}, band{150_400, 11},
		band{152_400, 12}, band{rest, 13}).wholeOver(941_300, 11.5),
	share: 0.2,
}

// The multiples are those of the main town, see Cantons.
var cantonal = map[string][]rule{
	"AG": {{
		single: parts(band{4_300, 0}, band{3_800, 1}, band{3_900, 2}, band{4_200, 3}, band{4_300, 4}, band{5_200, 5},
			band{7_400, 6}, band{8_600, 7}, band{9_600, 8}, band{11_800, 8.5}, band{11_700, 9}, band{35_300, 9.5},
			band{66_300, 10}, band{176_300, 10.5}, band{rest, 11}),
		split: 2, share: 0.3, least: 1, multiple: 1.03 + 0.96,
	}},
	"AI": {{
		single: parts(band{3_000, 0}, band{3_000, 1}, band{3_000, 2}, band{3_000, 3}, band{3_000, 4}, band{3_000, 5},
			band{4_000, 6}, band{4_000, 7}, band{4_000, 7.5}, band{10_000, 8}, band{34_000, 8.5}, band{66_000, 9},
			band{rest, 8.5}).wholeOver(200_000, 8),
		split: 2, share: 0.25, least: 0.5, multiple: 0.96 + 0.56,
	}},
	"AR": {{
		single:  upTo(band{417_200, 1}, band{rest, 4.0 / 3}),
		married: upTo(band{417_200, 0.75}, band{rest, 1}), multiple: 3.3 + 4.1,
	}},
	"BE": {{
		single: parts(band{27_700, 0.65}, band{27_700, 0.85}, band{55_400, 1.1}, band{55_400, 1.15}, band{110_800, 1.3},
			band{166_200, 1.6}, band{276_900, 1.85}, band{553_900, 1.9}, band{rest, 2}),
		married: parts(band{55_400, 0.65}, band{55_400, 0.9}, band{110_800, 1.15}, band{110_800, 1.3}, band{221_500, 1.5},
			band{332_300, 1.8}, band{553_900, 1.9}, band{rest, 2}),
		multiple: 2.975 + 1.54, exempt: 5_300,
	}},
	"BL": {{
		single: upTo(band{400_000, 2}, band{rest, 6}), most: 4.5, multiple: 1 + 0.65,
	}},
	"BS": {{
		single: parts(band{25_000, 3}, band{25_000, 4}, band{50_000, 6}, band{rest, 8}),
	}},
	"FR": {{
		single:           parts(band{50_000, 1}, band{50_000, 2}, band{50_000, 3}, band{50_000, 4}, band{rest, 5}),
		marriedAllowance: 10_000, multiple: 1 + 0.8, exempt: 10_000,
	}},
	"GE": {{
		single: upTo(band{18_700, 0}, band{22_530, 7.3}, band{24_784, 8.2}, band{27_036, 9.1}, band{29_290, 10},
			band{34_922, 10.9}, band{39_428, 11.3}, band{43_935, 12.3}, band{48_441, 12.8}, band{77_730, 13.2},
			band{127_297, 14.2}, band{171_231, 15}, band{193_762, 15.6}, band{277_125, 15.8}, band{295_150, 16},
			band{415_688, 16.8}, band{651_131, 17.6}, band{rest, 18}),
		split: 2, share: 0.2, multiple: 0.88*1.475 + 0.01 + 0.4549,
	}},
	"GL": {{single: flat(4), multiple: 0.58 + 0.61 + 0.017}},
	"GR": {{
		single: parts(band{16_895, 0}, band{1_090, 2.5}, band{1_090, 4}, band{1_090, 5}, band{1_090, 6}, band{1_090, 6.5},
			band{2_180, 7}, band{6_540, 8}, band{4_360, 8.5}, band{4_360, 9}, band{4_360, 9.5}, band{21_800, 10.3},
			band{21_800, 10.6}, band{21_800, 10.7}, band{109_000, 11.2}, band{109_000, 11.3}, band{109_000, 11.4},
			band{rest, 11.6}).wholeOver(780_440, 11),
		split: 1.9, yearly: 1.0 / 15, least: 1.5, most: 2, multiple: 0.92 + 0.88, exempt: 6_200,
	}},
	"JU": {{
		single:   parts(band{56_700, 1.1}, band{56_700, 1.3}, band{rest, 1.7}),
		married:  parts(band{56_700, 0.9}, band{56_700, 1.1}, band{rest, 1.3}),
		multiple: 2.85 + 1.9,
	}},
	// 1.4 percent instead of 1 percent until 2027 (StG § 259f).
	"LU": {{single: upTo(band{40_000, 0.5}, band{rest, 1.4}), multiple: 1.45 + 1.45}},
	"NE": {{
		single: upTo(band{7_700, 0}, band{10_300, 1.98}, band{15_500, 3.96}, band{20_600, 7.92}, band{30_900, 11.484},
			band{41_200, 11.781}, band{51_500, 12.177}, band{61_800, 12.672}, band{72_100, 13.167}, band{82_400, 13.662},
			band{92_700, 14.058}, band{103_000, 14.355}, band{113_300, 14.652}, band{123_600, 14.949}, band{133_900, 15.246},
			band{144_200, 15.345}, band{154_500, 15.444}, band{164_800, 15.543}, band{175_100, 15.741}, band{185_400, 15.939},
			band{206_000, 16.038}, band{309_000, 13.365}, band{412_000, 13.6125}, band{rest, 13.86}),
		split: 1 / 0.52, share: 0.25, least: 2.5, multiple: 1.24 + 0.65,
	}},
	"NW": {{
		single: parts(band{11_600, 0}, band{2_400, 0.5}, band{1_200, 1}, band{1_200, 1.2}, band{1_200, 1.4}, band{1_200, 1.6},
			band{1_200, 1.8}, band{1_200, 2}, band{1_200, 2.2}, band{1_200, 2.4}, band{1_200, 2.6}, band{8_000, 2.8},
			band{17_300, 2.9}, band{31_200, 3}, band{34_700, 3.1}, band{32_800, 3.2}, band{17_200, 3.3}, band{rest, 2.75}),
		split: 1.85, share: 0.25, least: 0.5, multiple: 2.66 + 2.35,
	}},
	"OW": {{single: flat(1.8), share: 0.4, multiple: 3.25 + 3.86}},
	"SG": {{single: flat(2.2), married: flat(2), multiple: 1.05 + 1.38}},
	"SH": {{
		single: parts(band{6_300, 0}, band{300, 1}, band{1_700, 2}, band{2_100, 3}, band{2_300, 4}, band{7_900, 5},
			band{7_900, 6}, band{7_900, 7}, band{7_900, 8}, band{12_600, 9}, band{12_600, 10}, band{71_500, 11},
			band{rest, 12}).wholeOver(210_100, 9.9),
		split: 1.9, share: 0.2, multiple: 0.76 + 0.83,
	}},
	"SO": {{
		single: parts(band{12_400, 0}, band{4_100, 4.5}, band{4_100, 5}, band{3_100, 6.5}, band{2_100, 8}, band{3_100, 9},
			band{11_300, 9.5}, band{15_500, 10}, band{45_400, 10.5}, band{rest, 11.5}).wholeOver(319_900, 10.5),
		split: 1.9, share: 0.25, multiple: 1.04 + 1.12,
	}},
	"SZ": {{
		single: parts(band{1_500, 0.25}, band{1_300, 0.5}, band{1_100, 0.75}, band{1_000, 1}, band{1_000, 1.25},
			band{1_100, 1.5}, band{1_300, 1.75}, band{1_800, 2}, band{2_400, 2.25}, band{3_600, 2.5}, band{5_900, 2.75},
			band{8_200, 3}, band{10_500, 3.25}, band{11_600, 3.5}, band{9_300, 3.65}, band{rest, 3.9}).wholeOver(258_800, 3.65),
		split: 1.9, yearly: 1.0 / 25, most: 1.5, multiple: 1.1 + 1.75,
	}},
	"TG": {{single: flat(2.4), married: flat(2), multiple: 1.09 + 1.42}},
	"TI": {{
		single: upTo(band{12_500, 0.16}, band{17_400, 5.232}, band{20_800, 5.949}, band{26_000, 3.923}, band{30_100, 7.499},
			band{39_900, 9.461}, band{52_700, 10.377}, band{58_100, 10.988}, band{73_000, 11.8}, band{91_400, 11.597},
			band{113_900, 12.47}, band{227_800, 13.08}, band{380_600, 14.04}, band{rest, 14}),
		married: upTo(band{20_400, 0.145}, band{24_800, 3.923}, band{28_200, 4.36}, band{33_100, 2.616}, band{42_300, 3.923},
			band{47_800, 6.54}, band{60_600, 7.848}, band{79_800, 10.116}, band{90_400, 11.074}, band{122_600, 12.645},
			band{141_000, 12.034}, band{183_200, 12.906}, band{227_800, 13.777}, band{303_900, 14.302}, band{761_400, 14.65},
			band{rest, 14}),
		yearly: annuityTI, least: 2, most: 3, multiple: 1 + 0.93,
	}},
	"UR": {{single: flat(1.9), multiple: 1 + 0.95}},
	"VD": {{
		single: upTo(band{1_600, 1}, band{3_400, 2}, band{5_100, 3}, band{8_300, 4}, band{11_900, 5}, band{15_100, 6},
			band{23_600, 7}, band{40_500, 8}, band{57_200, 9}, band{74_400, 10}, band{91_200, 11}, band{108_100, 12},
			band{135_000, 12.5}, band{162_000, 13}, band{192_500, 13.5}, band{223_000, 14}, band{256_000, 14.5},
			band{291_700, 15}, band{rest, 15.5}),
		split: 1.8, share: 0.2, multiple: 1.55 + 0.785,
	}},
	// Canton and municipality have tariffs of their own, and each its limits.
	"VS": {
		{
			single: between{{6_300, 2}, {12_700, 2.7992}, {19_000, 3.6915}, {25_400, 4.5982}, {38_100, 6.2978}},
			yearly: annuityVS, least: 2, most: 4, marriedDiscount: 2, marriedDiscountMost: 2_450,
		},
		{
			single: between{{5_000, 2}, {10_000, 2.7}, {15_000, 3.6}, {20_000, 4.4}, {30_000, 5.8}},
			yearly: annuityVS, least: 2, multiple: 1.1, mostAfter: 4, marriedDiscount: 2, marriedDiscountMost: 2_450,
		},
	},
	"ZG": {{
		single: parts(band{1_100, 0.5}, band{2_200, 1}, band{2_800, 2}, band{4_000, 3}, band{5_200, 3.25}, band{5_800, 3.5},
			band{5_800, 4}, band{8_000, 4.5}, band{11_500, 5.5}, band{13_300, 5.5}, band{15_000, 6.5}, band{20_100, 8},
			band{25_300, 10}, band{29_800, 9}, band{rest, 8}),
		married: parts(band{2_200, 0.5}, band{4_400, 1}, band{5_600, 2}, band{8_000, 3}, band{10_400, 3.25}, band{11_600, 3.5},
			band{11_600, 4}, band{16_000, 4.5}, band{23_000, 5.5}, band{26_600, 5.5}, band{30_000, 6.5}, band{40_200, 8},
			band{50_600, 10}, band{59_600, 9}, band{rest, 8}),
		share: 0.3, highShare: 0.4, highFrom: 230_400, least: 1, multiple: 0.78 + 0.52,
	}},
	"ZH": {{
		single: parts(band{7_000, 0}, band{5_000, 2}, band{4_800, 3}, band{8_000, 4}, band{9_700, 5}, band{11_200, 6},
			band{13_100, 7}, band{17_600, 8}, band{34_000, 9}, band{33_700, 10}, band{53_300, 11}, band{69_300, 12},
			band{rest, 13}),
		married: parts(band{14_100, 0}, band{6_400, 2}, band{8_100, 3}, band{9_800, 4}, band{11_200, 5}, band{14_500, 6},
			band{32_200, 7}, band{32_400, 8}, band{48_500, 9}, band{57_900, 10}, band{62_900, 11}, band{72_600, 12},
			band{rest, 13}),
		yearly: 1.0 / 20, least: 2, multiple: 0.95 + 1.19,
	}},
}

// Ticino and Valais tax the payout at the rate of the yearly annuity it would
// buy, which depends on the age. Their table is not published with the rules;
// these shares are worked out from published results for age 65.
const (
	annuityTI = 0.0506
	annuityVS = 0.02765
)
