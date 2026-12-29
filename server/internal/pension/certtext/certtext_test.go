package certtext

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// All certificates here are made up. A tab is a wide space between columns.
var certificates = map[string]struct{ rows, want string }{
	"German, a table by age": {`
Vorsorgeausweis	gültig ab 01.01.2026
Muster Pensionskasse	Musterstrasse 1, 3000 Musterhausen
Erstellt am 14.01.2026
Geburtsdatum	12.04.1985
Eintritt in die Pensionskasse	01.03.2015
Ordentliche Pensionierung	30.04.2050
AHV-Lohn	CHF	96'000.00
Koordinationsabzug	CHF	26'460.00
Versicherter Lohn	CHF	69'540.00
Entwicklung des Altersguthabens
Altersguthaben per 31.12.2024	CHF	118'420.15
Zins 2025 (2.00%)	CHF	2'368.40
Altersgutschriften 2025	CHF	10'431.00
Altersguthaben per 31.12.2025	CHF	131'219.55
davon Altersguthaben nach BVG	CHF	70'112.30
Austrittsleistung per 31.12.2025	CHF	131'219.55
Voraussichtliche Altersleistungen (Projektionszins 1.50%)
Alter	Altersguthaben	Umwandlungssatz	Jährliche Altersrente	Monatliche Altersrente
65	622'340	5.20%	32'361	2'697
64	588'105	5.05%	29'699	2'475
63	554'630	4.90%	27'176	2'265
60	457'900	4.45%	20'376	1'698
Leistungen bei Invalidität
Jährliche Invalidenrente	CHF	41'724.00
Jährliche Partnerrente	CHF	27'816.00
Maximal mögliche Einkaufssumme	CHF	84'500.00
Maximaler Vorbezug für Wohneigentum	CHF	131'219.55
Getätigter Vorbezug für Wohneigentum	CHF	30'000.00
`, `{"asOf":"2026-01-01","savings":13121955,"projected":62234000,"interestBps":150,"yearlyPension":3236100,"maxBuyIn":8450000,"homeWithdrawal":3000000,
"early":[{"age":60,"capital":45790000,"yearlyPension":2037600},{"age":63,"capital":55463000,"yearlyPension":2717600},{"age":64,"capital":58810500,"yearlyPension":2969900}]}`},

	"German, one row a number": {`
Persönlicher Ausweis
Stand per 1. Januar 2027
Vorhandenes Sparguthaben	CHF 88 250.40
Sparguthaben gemäss BVG	CHF 51 004.10
Voraussichtliches Sparkapital im Alter 65 ohne Zins	CHF 402 118.00
Voraussichtliches Sparkapital im Alter 65 mit 1.25% Zins	CHF 455 903.00
Umwandlungssatz im Alter 65	5.40%
Voraussichtliche jährliche Altersrente ab Alter 65	CHF 24 618.75
Pensionierten-Kinderrente pro Kind	CHF 4 923.75
Einkaufsmöglichkeit	CHF 12 480.00
Einkaufsmöglichkeit für vorzeitige Pensionierung	CHF 99 000.00
Für Wohneigentum verfügbar	CHF 88 250.40
`, `{"asOf":"2027-01-01","savings":8825040,"projected":45590300,"interestBps":125,"yearlyPension":2461875,"maxBuyIn":1248000,"homeWithdrawal":null,"early":[]}`},

	"French": {`
Certificat de prévoyance	valable dès le 01.01.2026
Date de naissance	03.09.1979
Salaire assuré	CHF	74'000.00
Avoir de vieillesse au 31.12.2025	CHF	210'550.00
dont avoir de vieillesse selon LPP	CHF	120'300.00
Prestation de libre passage au 31.12.2025	CHF	210'550.00
Prestations de vieillesse prévisibles, taux d'intérêt de projection 1,25%
Âge	Avoir de vieillesse	Taux de conversion	Rente annuelle de vieillesse
62 ans	401'200.00	5,00 %	20'060.00
65 ans	470'900.00	5,30 %	24'957.70
Rente annuelle d'invalidité	CHF	44'400.00
Rente annuelle de conjoint	CHF	29'600.00
Somme de rachat maximale possible	CHF	0.00
Montant maximum disponible pour la propriété du logement	CHF	210'550.00
Versement anticipé effectué pour la propriété du logement	CHF	45'000.00
`, `{"asOf":"2026-01-01","savings":21055000,"projected":47090000,"interestBps":125,"yearlyPension":2495770,"maxBuyIn":null,"homeWithdrawal":4500000,
"early":[{"age":62,"capital":40120000,"yearlyPension":2006000}]}`},

	"Italian": {`
Certificato di previdenza	valido dal 1° gennaio 2026
Data di nascita	21.02.1990
Avere di vecchiaia	CHF	64'310.20
di cui avere di vecchiaia LPP	CHF	50'100.00
Avere di vecchiaia presumibile a 65 anni con interessi (1.00%)	CHF	511'000.00
Avere di vecchiaia presumibile a 65 anni senza interessi	CHF	420'000.00
Rendita di vecchiaia annua a 65 anni	CHF	26'572.00
Rendita annua per coniuge	CHF	17'000.00
Riscatto massimo possibile	CHF	33'750.00
`, `{"asOf":"2026-01-01","savings":6431020,"projected":51100000,"interestBps":100,"yearlyPension":2657200,"maxBuyIn":3375000,"homeWithdrawal":null,"early":[]}`},

	"English": {`
Pension certificate as at 31/12/2025
Date of birth	05/06/1988
Retirement savings	CHF	97,400.00
Mandatory retirement savings (BVG)	CHF	61,000.00
Projected retirement savings at age 65 with interest of 1.5%	CHF	540,200.00
Conversion rate at 65	5.0%
Annual retirement pension at age 65	CHF	27,010.00
Monthly retirement pension at age 65	CHF	2,250.85
Maximum buy-in	CHF	55,000.00
`, `{"asOf":"2025-12-31","savings":9740000,"projected":54020000,"interestBps":150,"yearlyPension":2701000,"maxBuyIn":5500000,"homeWithdrawal":null,"early":[]}`},

	"a plan that pays capital only": {`
Vorsorgeausweis per 01.01.2026
Alterskapital am 01.01.2026	45'000.00
Voraussichtliches Alterskapital
im Alter 65	210'000.00
im Alter 60	160'000.00
`, `{"asOf":"2026-01-01","savings":4500000,"projected":21000000,"interestBps":null,"yearlyPension":null,"maxBuyIn":null,"homeWithdrawal":null,
"early":[{"age":60,"capital":16000000,"yearlyPension":null}]}`},

	"the date below its heading, the pension a month": {`
Leistungsausweis
01.01.2026
Austrittsleistung	CHF 150'000.-
Voraussichtliche monatliche Altersrente im Alter 65	CHF 2'500.-
Voraussichtliche Altersrente im Alter 65	CHF 30'000.-
Projiziertes Altersguthaben im Alter 65	CHF 600'000.-
`, `{"asOf":"2026-01-01","savings":15000000,"projected":60000000,"interestBps":null,"yearlyPension":3000000,"maxBuyIn":null,"homeWithdrawal":null,"early":[]}`},

	"two columns, and names above their numbers": {`
Vorsorgeausweis per 01.01.2026
Altersguthaben per 01.01.2026	131’219.55	Maximale Einkaufssumme	84’500.00
Invalidenrente	41'724.00	Austrittsleistung	131'219.55
Voraussichtliches Altersguthaben im Alter 65
ohne Zins	CHF	540'000.00
mit Zins von 1.5%	CHF	622'340.00
Voraussichtliche Altersrente im Alter 65	CHF 2'697.00	monatlich
Voraussichtliche Altersrente im Alter 65	CHF 32'361.00	jährlich
`, `{"asOf":"2026-01-01","savings":13121955,"projected":62234000,"interestBps":150,"yearlyPension":3236100,"maxBuyIn":8450000,"homeWithdrawal":null,"early":[]}`},

	"spaces within the numbers, headings above": {`
Vorsorgeausweis	gültig ab01.01 .2026
Altersguthaben am 01.01 2026	99 '937.30	145 '607 .20
Leistungen	Im Alter 65 am 01.08 .2050	360 '637 90	19 '029 75
im Alter	Im Alter 63 am 01.08.2048	328 ' 840 55	16 ' 203 7 0
Verwendeter Projektionszinssatz
BVG-Teil / überobligatorischer Teil	1,250 % / 1,250 %
Einkauf in die Pensionskasse per 01.01.2026
Altersguthaben	CHF	38'384.15
Einkäufe Mitglied	CHF	5'700.00
`, `{"asOf":"2026-01-01","savings":14560720,"projected":36063790,"interestBps":125,"yearlyPension":1902975,"maxBuyIn":3838415,"homeWithdrawal":null,
"early":[{"age":63,"capital":32884055,"yearlyPension":1620370}]}`},

	"no value at 65, two interest rates": {`
Certificato di previdenza al 01.01.2026
Avere di vecchiaia	524'947.90
Proiezione con interesse del 1.25% (LPP) e del 2.00%
Pensionamento all'età di 63	610'200.00	32'950.00
Pensionamento all'età di 64	640'100.00	34'885.00
`, `{"asOf":"2026-01-01","savings":52494790,"projected":null,"interestBps":null,"yearlyPension":null,"maxBuyIn":null,"homeWithdrawal":null,
"early":[{"age":63,"capital":61020000,"yearlyPension":3295000},{"age":64,"capital":64010000,"yearlyPension":3488500}]}`},

	"other cases of the projection, amounts split by law": {`
Certificat de prévoyance	valable dès le 01.01.2026
Avoir de vieillesse au 01.01.2026	55'127.90	15'890.10	71'018.00
Prestations projetées avec 2%	obligatoire	surobligatoire	Total
Rente de vieillesse annuelle en cas de retraite au 01.10.2046	11'517.00	4'112.00	15'629.00
ou capital pour la vieillesse	221'486.00	79'063.00	300'549.00
Avec un intérêt supérieur de 1%, capital de vieillesse projeté	350'000.00
Rachat avec remboursement	30'000.00
Montant de rachat maximal	1'538.00
`, `{"asOf":"2026-01-01","savings":7101800,"projected":30054900,"interestBps":200,"yearlyPension":1562900,"maxBuyIn":153800,"homeWithdrawal":null,"early":[]}`},

	"a letter": {`
Guten Tag
Ihre Rechnung vom 03.02.2026 über CHF 1'250.00 ist noch offen.
Bitte zahlen Sie bis am 28.02.2026.
`, `{"asOf":null,"savings":null,"projected":null,"interestBps":null,"yearlyPension":null,"maxBuyIn":null,"homeWithdrawal":null,"early":[]}`},
}

func TestRead(t *testing.T) {
	for name, c := range certificates {
		got := Read(strings.Split(strings.TrimSpace(c.rows), "\n"))
		var want Values
		if err := json.Unmarshal([]byte(c.want), &want); err != nil {
			t.Fatal(name, err)
		}
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Errorf("%s\n got %s\nwant %s", name, a, b)
		}
		if got.Empty() != (name == "a letter") {
			t.Errorf("%s: empty %v", name, got.Empty())
		}
	}
}

func TestAmounts(t *testing.T) {
	for text, want := range map[string]int64{
		"1'234.50": 123450, "12 345.00": 1234500, "12.345,60": 1234560, "12,345.60": 1234560,
		"CHF 1'000.--": 100000, "950.05": 95005, "12345": 1234500, "2026": -1, "am 01.01.2026": -1, "5.20%": -1, "Alter 65": -1,
	} {
		r := parseCells([]string{text})
		got := int64(-1)
		if len(r.amounts) > 0 {
			got = r.amounts[0]
		}
		if got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}

func TestAmountsAfterASpace(t *testing.T) {
	for text, want := range map[string]struct {
		age     int
		amounts []int64
	}{
		"Voraussichtliches Altersguthaben im Alter 65 455'903.00": {65, []int64{45590300}},
		"Projected savings at age 65 455,903":                     {65, []int64{45590300}},
		"Avoir à l'âge 63 401 200.00":                             {63, []int64{40120000}},
		"Altersrente im Alter 65 812.40":                          {65, []int64{81240}},
		"65 622'340 32'361":                                       {65, []int64{62234000, 3236100}},
		"64 588.105 29.699":                                       {64, []int64{58810500, 2969900}},
		"63 554 630 27 176":                                       {63, []int64{55463000, 2717600}},
		"65 812.00":                                               {0, []int64{6581200}},
		"CHF 65 812.40":                                           {0, []int64{6581240}},
	} {
		if r := parseCells([]string{text}); r.age != want.age || !slices.Equal(r.amounts, want.amounts) {
			t.Errorf("%q: age %d, amounts %v, want %+v", text, r.age, r.amounts, want)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, c := range certificates {
		f.Add(c.rows)
	}
	f.Fuzz(func(t *testing.T, text string) { Read(strings.Split(text, "\n")) })
}
