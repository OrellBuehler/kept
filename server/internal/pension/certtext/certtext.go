// Package certtext reads the numbers of a pension certificate out of the rows
// of its text. Every fund has a layout of its own, but in each language they use
// the same few names for the same numbers: the names decide, never the fund.
// What is not clear stays empty; the user checks the numbers before saving.
package certtext

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
)

const (
	referenceAge = 65
	firstAge     = 58
	// A yearly pension is this part of the savings it is worked out from.
	leastConversion = 0.03
	mostConversion  = 0.08
	// The interest certificates project with, in hundredths of a percent.
	mostInterestBps = 400
	// Without the word interest, only a percentage this small is one.
	surelyInterestBps = 300
	// The heading with the date of the certificate stands near the top.
	headingRows = 30
)

// Early is what the certificate says for an age before 65.
type Early struct {
	Age           int    `json:"age"`
	Capital       int64  `json:"capital"`
	YearlyPension *int64 `json:"yearlyPension"`
}

// Values are the numbers found, in CHF minor units; nil is not found.
type Values struct {
	AsOf           *string `json:"asOf"`
	Savings        *int64  `json:"savings"`
	Projected      *int64  `json:"projected"`
	InterestBps    *int64  `json:"interestBps"`
	YearlyPension  *int64  `json:"yearlyPension"`
	MaxBuyIn       *int64  `json:"maxBuyIn"`
	HomeWithdrawal *int64  `json:"homeWithdrawal"`
	Early          []Early `json:"early"`
}

func (v Values) Empty() bool {
	return v.Savings == nil && v.Projected == nil && v.YearlyPension == nil && v.MaxBuyIn == nil && len(v.Early) == 0
}

func words(list ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:` + strings.Join(list, "|") + `)`)
}

// The names, in German, French, Italian and English. In rows their spaces are
// single and their apostrophes straight.
var (
	heading = words(`vorsorgeausweis`, `versicherungsausweis`, `leistungsausweis`, `persönlicher ausweis`, `pensionskassenausweis`,
		`certificat (?:de prévoyance|personnel|d'assurance)`, `certificato (?:di previdenza|personale|d'assicurazione|assicurativo)`,
		`(?:pension|benefits?|insurance|personal) (?:certificate|statement)`,
		`gültig (?:ab|per)`, `stichtag`, `stand (?:per|am)`, `valable (?:dès|au|à partir)`, `état au`, `situation au`,
		`valido dal`, `stato al`, `situazione al`, `valid (?:from|as of|as at)`, `as (?:of|at)`, `status (?:as of|per)`)
	otherDate = words(`geburt`, `geboren`, `naissance`, `né(?:e)? le`, `nascita`, `birth`, `eintritt`, `entrée`, `entrata`, `entry`, `joined`,
		`druck`, `erstellt`, `imprimé`, `établi le`, `stampat`, `printed`, `issued`, `pensionierung`, `retraite`, `pensionamento`, `retirement`)

	savings = words(`altersguthaben`, `alterskapital`, `sparguthaben`, `sparkapital`, `alterskonto`, `vorsorgekapital`, `vorsorgeguthaben`,
		`avoirs? de vieillesse`, `capital (?:de |pour la )?vieillesse`, `capital[ -]épargne`, `avoirs? d'épargne`, `capital d'épargne`, `capital de prévoyance`,
		`aver[ei] di vecchiaia`, `capitale di vecchiaia`, `capitale di risparmio`, `aver[ei] di risparmio`, `capitale di previdenza`,
		`retirement (?:savings|assets|capital|credit balance)`, `savings (?:capital|balance|assets)`, `accumulated (?:savings|capital)`, `pension assets`)
	leaving = words(`austrittsleistung`, `freizügigkeitsleistung`, `prestation de (?:sortie|libre[ -]passage)`,
		`prestazione (?:di|d') ?(?:uscita|libero passaggio)`, `vested benefits?`, `termination benefits?`, `leaving benefits?`)
	// Of the savings that the law requires, or of a part of them, of someone else, or a limit.
	partOnly = words(`davon`, `\bBVG\b`, `obligatori`, `\bdont\b`, `\bLPP\b`, `\bdi cui\b`, `of which`, `mandatory`, `minimum`, `gutschrift`, `bonification`,
		`accredit`, `\bcredits\b`, `eintritts?`, `eingebracht`, `heirat`, `mariage`, `matrimonio`, `marriage`, `mit 50`, `alter 50`, `50 ans`, `50 anni`, `age 50`,
		`todesfall`, `décès`, `decesso`, `death`, `einlage`, `apport`, `beitr[aä]g`, `cotisation`, `contribut`, `maximal`, `\bmax\.`)

	projected = words(`voraussichtlich`, `projizier`, `projektion`, `hochgerechnet`, `prognos`, `mutmasslich`, `erwartet`, `künftig`, `bei pensionierung`,
		`im pensionierungszeitpunkt`, `im rücktrittsalter`, `oder (?:als )?kapital`, `ou capital`, `o capitale`, `or (?:a |as a )?(?:lump sum|capital)`, `im referenzalter`, `schlussalter`, `projeté`, `projection`, `prévisible`, `présumé`, `probable`, `extrapolé`,
		`futur`, `à la retraite`, `à l'âge (?:de la retraite|de référence|terme)`, `âge de référence`, `previst`, `presumibil`, `presunt`, `proiettat`, `al pensionamento`, `età di riferimento`,
		`projected`, `expected`, `estimated`, `prospective`, `at retirement`, `reference age`, `mit zins`, `inkl\.? zins`, `avec intérêts?`, `con interess`, `with interest`, `incl\.? interest`)
	// calculated tells an interest without calling it one: "projected with 1.75%".
	calculated = words(`projizier`, `projektion`, `hochgerechnet`, `hochrechnung`, `projeté`, `projection`, `extrapol`, `proiettat`, `proiezione`, `projected`)
	// otherCase is the same projection with less or more interest.
	otherCase       = words(`tiefer`, `höher`, `niedriger`, `inférieur`, `supérieur`, `plus (?:bas|haut|élevé)`, `inferior`, `superior`, `più (?:bass|alt)`, `lower`, `higher`)
	withoutInterest = words(`ohne zins`, `sans intérêts?`, `senza interess`, `without interest`, `excl\.? interest`)
	withInterest    = words(`zins`, `verzinsung`, `\bintérêts?\b`, `\binteress[ei]\b`, `\binterest\b`)

	pension = words(`altersrente`, `pensionierungsrente`, `rentes? (?:annuelle )?de (?:vieillesse|retraite)`, `rendit[ae] (?:annua )?di vecchiaia`, `rendit[ae] (?:annua )?di pensionamento`,
		`(?:retirement|old[ -]age) (?:pension|annuity)`, `annual pension`, `yearly pension`, `pension at`)
	// Other pensions, and what is not a yearly amount.
	otherPension = words(`kinder`, `enfant`, `figli`, `child`, `invalid`, `disab`, `partner`, `ehegatten`, `conjoint`, `coniug`, `spouse`, `witwe`, `veuve`, `veuf`, `vedov`,
		`waisen`, `orphelin`, `orfan`, `überbrückung`, `überbrueckung`, `pont`, `transitori`, `ponte`, `bridging`, `\bAHV\b`, `\bAVS\b`)
	monthly    = words(`monat`, `mensuel`, `par mois`, `mensil`, `al mese`, `month`)
	conversion = words(`umwandlungs?satz`, `taux de conversion`, `(?:tasso|aliquota) di conversione`, `conversion rate`)

	buyIn = words(`einkaufs?summe`, `einkaufs?möglichkeit`, `einkaufs?potential`, `einkaufs?potenzial`, `möglicher? einkauf`, `maximaler? einkauf`, `einkauf in`, `einkaufs?betrag`, `einkaufs?limite`,
		`rachat`, `achat d'années`, `riscatto`, `buy[ -]?ins?\b`, `purchase (?:of|amount|sum)`, `voluntary (?:purchase|contribution)`)
	otherBuyIn = words(`vorzeitig`, `frühpensionierung`, `anticipé`, `anticipat`, `early retirement`, `getätigt`, `geleistet`, `bisherig`, `effectué`, `effettuat`, `\bmade\b`, `paid`, `überbrückung`,
		`einkäufe`, `rachats? (?:membre|personnel)`, `rückgewähr`, `rückerstattung`, `remboursement`, `rimborso`, `refund`, `repayment`,
		`scheidung`, `divorce`, `divorzio`)

	limit = words(`maxim`, `massim`, `\bmax\.`, `möglich`, `possib`, `limit`, `höchst`)

	home = words(`wohneigentum`, `\bWEF\b`, `vorbez[uü]g`, `propriété du logement`, `encouragement à la propriété`, `\bEPL\b`, `versements? anticipés?`, `proprietà d'abitazioni?`, `\bPPA\b`,
		`preliev[oi] anticipat[oi]`, `home ownership`, `residential property`, `early withdrawal`)
	// Certificates also name what could still be taken out: only what was counts.
	withdrawn = words(`getätigt`, `bezogen`, `bisherig`, `erfolgt`, `vorgenommen`, `ausbezahlt`, `rückzahlbar`, `offen`, `zurückzuzahlen`, `effectué`, `perçu`, `versé`, `remboursable`, `à rembourser`,
		`effettuat`, `percepit`, `rimbors`, `withdrawn`, `already`, `made`, `repay`, `outstanding`, `vorbezug vom`, `versement anticipé du`, `prelievo anticipato del`)
	couldWithdraw = words(`möglich`, `verfügbar`, `maximal`, `\bmax\.`, `höchst`, `possible`, `disponible`, `possibil`, `disponibil`, `massim`, `available`, `maximum`, `eligible`)
)

const months = `januar|jänner|februar|märz|april|mai|juni|juli|august|september|oktober|november|dezember|` +
	`janvier|février|mars|avril|juin|juillet|août|septembre|octobre|novembre|décembre|` +
	`gennaio|febbraio|marzo|aprile|maggio|giugno|luglio|agosto|settembre|ottobre|dicembre|` +
	`january|february|march|may|june|july|october|december`

// monthNumbers are told apart by their beginning.
var monthNumbers = []struct {
	start string
	month int
}{
	{"jan", 1}, {"jän", 1}, {"gen", 1}, {"feb", 2}, {"fév", 2}, {"mär", 3}, {"mar", 3}, {"apr", 4}, {"avr", 4}, {"mai", 5}, {"mag", 5}, {"may", 5},
	{"juni", 6}, {"juin", 6}, {"june", 6}, {"giu", 6}, {"juli", 7}, {"juil", 7}, {"july", 7}, {"lug", 7}, {"aug", 8}, {"aoû", 8}, {"ago", 8},
	{"sep", 9}, {"set", 9}, {"okt", 10}, {"oct", 10}, {"ott", 10}, {"nov", 11}, {"dez", 12}, {"déc", 12}, {"dic", 12}, {"dec", 12},
}

var (
	datePattern = regexp.MustCompile(`(?i)\b(?:(\d{1,2}) ?\. ?(\d{1,2})(?: ?\. ?| )((?:19|20)\d{2})|(\d{1,2})\.(\d{1,2})\.(\d{2})|(\d{1,2})/(\d{1,2})/(\d{4})|(\d{4})-(\d{2})-(\d{2})|(\d{1,2})(?:\.|er|º|°|st|nd|rd|th)? ?(` + months + `) (\d{4}))\b`)
	percent     = regexp.MustCompile(`(\d{1,2}(?:[.,]\d{1,3})?) ?%`)
	// Groups of three in the Swiss way, or centimes, or at least four digits. All
	// groups of a number are separated by the same character.
	amountPattern = regexp.MustCompile(`(?:\d{1,3}(?:'\d{3})+|\d{1,3}(?:\.\d{3})+|\d{1,3}(?:,\d{3})+|\d{1,3}(?: \d{3})+)(?:[.,](?:\d{2}|-{1,2}|–))?|\d+[.,]\d{2}|\d{4,}`)
	// Where a space ends a number and does not group its digits: after an age, which
	// "65 250 000" starts with as well, and before a number grouped in another way.
	apart = []*regexp.Regexp{
		regexp.MustCompile(`(?i)((?:\balter|\bage|âge|\betà) (?:5[89]|6[0-9]|70)) (\d)`),
		regexp.MustCompile(`\b(5[89]|6[0-9]|70) (\d{3} \d{3})`),
		regexp.MustCompile(`(\d) (\d{1,3}['.,]\d{3})`),
	}
	agePattern = regexp.MustCompile(`\b(5[89]|6[0-9]|70)(?:[.,/ ]0{1,2})?\b`)
	// name is a word long enough to be the name of an amount.
	name        = regexp.MustCompile(`\p{L}{5,}`)
	glued       = regexp.MustCompile(`(\p{L})(\d)`)
	spacedGroup = regexp.MustCompile(`(\d) ?' ?(\d{3})`)
	spacedCents = regexp.MustCompile(`('\d{3}) ?\.? ?(\d) ?(\d)(\t|$)`)
	spaces      = regexp.MustCompile(`[ \x{a0}\x{202f}\x{2009}]+`)
)

// row is a row taken apart.
type row struct {
	text    string
	dates   []string
	percent []int64
	amounts []int64
	// age is the retirement age the row is about; 0 for none.
	age int
}

// parseLine gives the rows of a line: two where a page has two columns, each with
// a name and its amount.
func parseLine(line string) []row {
	line = strings.NewReplacer("’", "'", "‘", "'", "`", "'", "´", "'", "\u00ad", "").Replace(line)
	line = glued.ReplaceAllString(line, "$1 $2")
	// Some PDFs put spaces into their numbers: "360 '637 90" is 360'637.90.
	line = spacedGroup.ReplaceAllString(line, "$1'$2")
	line = spacedCents.ReplaceAllString(line, "$1.$2$3$4")
	var out []row
	var cells []string
	numbers := false
	for _, cell := range strings.Split(line, "\t") {
		cell = strings.TrimSpace(spaces.ReplaceAllString(cell, " "))
		if numbers && name.MatchString(cell) && !monthly.MatchString(cell) {
			out, cells, numbers = append(out, parseCells(cells)), nil, false
		}
		cells, numbers = append(cells, cell), numbers || parseCells([]string{cell}).hasNumbers()
	}
	return append(out, parseCells(cells))
}

func (r row) hasNumbers() bool { return len(r.amounts)+len(r.percent) > 0 }

func parseCells(cells []string) row {
	r := row{text: strings.Join(cells, " ")}
	// A tab never belongs to a number.
	rest := strings.Join(cells, "\t")
	rest = datePattern.ReplaceAllStringFunc(rest, func(m string) string {
		if d := dateOf(datePattern.FindStringSubmatch(m)); d != "" {
			r.dates = append(r.dates, d)
		}
		return "\t"
	})
	rest = percent.ReplaceAllStringFunc(rest, func(m string) string {
		if bps, ok := parseNumber(percent.FindStringSubmatch(m)[1]); ok {
			r.percent = append(r.percent, bps)
		}
		return "\t"
	})
	for _, space := range apart {
		rest = space.ReplaceAllString(rest, "$1\t$2")
	}
	rest = amountPattern.ReplaceAllStringFunc(rest, func(m string) string {
		if v, ok := parseAmount(m); ok {
			r.amounts = append(r.amounts, v)
		}
		return "\t"
	})
	if m := agePattern.FindStringSubmatch(rest); m != nil {
		r.age, _ = strconv.Atoi(m[1])
	}
	return r
}

func dateOf(m []string) string {
	pick := func(a, b, c int) (string, string, string) { return m[a], m[b], m[c] }
	day, month, year := pick(1, 2, 3)
	switch {
	case m[4] != "":
		day, month, year = pick(4, 5, 6)
	case m[7] != "":
		day, month, year = pick(7, 8, 9)
	case m[10] != "":
		year, month, day = pick(10, 11, 12)
	case m[13] != "":
		day, year = m[13], m[15]
		for _, n := range monthNumbers {
			if strings.HasPrefix(strings.ToLower(m[14]), n.start) {
				month = strconv.Itoa(n.month)
				break
			}
		}
	}
	if len(year) == 2 {
		year = "20" + year
	}
	pad := func(v string) string { return strings.Repeat("0", max(0, 2-len(v))) + v }
	if date := year + "-" + pad(month) + "-" + pad(day); form.IsDate(date) {
		return date
	}
	return ""
}

// parseNumber gives hundredths; a third decimal is dropped.
func parseNumber(text string) (int64, bool) {
	whole, decimals, _ := strings.Cut(strings.ReplaceAll(text, ",", "."), ".")
	v, err := strconv.ParseInt(whole+(decimals + "00")[:2], 10, 64)
	return v, err == nil
}

// parseAmount reads the notations of a printed amount. A single group of three
// after a point or a comma is a thousand, as no amount has three decimals.
func parseAmount(text string) (int64, bool) {
	text = strings.TrimRight(text, "-–.,")
	decimals := ""
	if at := strings.LastIndexAny(text, ".,"); at >= 0 && len(text)-at-1 == 2 {
		text, decimals = text[:at], text[at+1:]
	}
	digits := strings.NewReplacer("'", "", ".", "", ",", "", " ", "").Replace(text)
	// Four digits alone are a year at least as often as an amount.
	if decimals == "" && len(digits) == 4 && digits == text && (strings.HasPrefix(digits, "19") || strings.HasPrefix(digits, "20")) {
		return 0, false
	}
	v, err := strconv.ParseInt(digits+(decimals + "00")[:2], 10, 64)
	return v, err == nil && len(digits) <= 9
}

// atAge gathers what the rows say for one retirement age.
type atAge struct {
	capital, pension int64
	rate             int64
}

type reader struct {
	rows []row
	ages map[int]*atAge
	out  Values
}

// Read takes the rows as pdfread.ReadRows gives them.
func Read(lines []string) Values {
	r := reader{ages: map[int]*atAge{}}
	for _, line := range lines {
		r.rows = append(r.rows, parseLine(line)...)
	}
	r.wrapped()
	r.asOf()
	r.projections()
	r.today()
	r.buyInAndHome()
	r.fill()
	return r.out
}

// wrapped completes rows such as "with interest 455'903", whose name stands on a
// row above that has no amount.
func (r *reader) wrapped() {
	above, rows := row{}, 0
	for i := range r.rows {
		x := &r.rows[i]
		if !x.hasNumbers() {
			above, rows = *x, 0
			continue
		}
		rows++
		// A buy-in may be headed as such and then called the savings it leads to.
		if rows <= 3 && buyIn.MatchString(above.text) && !otherBuyIn.MatchString(above.text) && savings.MatchString(x.text) {
			x.text = above.text
			continue
		}
		named := slices.ContainsFunc([]*regexp.Regexp{savings, leaving, pension, otherPension, conversion, buyIn, home}, func(re *regexp.Regexp) bool { return re.MatchString(x.text) })
		if rows > 3 || x.age != 0 || named || partOnly.MatchString(x.text) && len(x.amounts) > 0 {
			continue
		}
		x.text, x.age = above.text+" "+x.text, above.age
		if len(x.dates) == 0 {
			x.dates = above.dates
		}
	}
}

func (r *reader) asOf() {
	for _, pass := range []func(row) bool{
		func(x row) bool { return heading.MatchString(x.text) && !otherDate.MatchString(x.text) },
		func(x row) bool {
			return (savings.MatchString(x.text) || leaving.MatchString(x.text)) && !projected.MatchString(x.text) && !partOnly.MatchString(x.text)
		},
	} {
		for i, x := range r.rows {
			if i >= headingRows && r.out.AsOf == nil && heading.MatchString(x.text) {
				continue
			}
			if !pass(x) {
				continue
			}
			dates := x.dates
			// The date may stand on the row below its heading.
			if len(dates) == 0 && i+1 < len(r.rows) && len(r.rows[i+1].amounts) == 0 && !otherDate.MatchString(r.rows[i+1].text) {
				dates = r.rows[i+1].dates
			}
			if len(dates) > 0 && (r.out.AsOf == nil || dates[len(dates)-1] > *r.out.AsOf && !heading.MatchString(x.text)) {
				r.out.AsOf = &dates[len(dates)-1]
				if heading.MatchString(x.text) {
					return
				}
			}
		}
		if r.out.AsOf != nil {
			return
		}
	}
}

func (r *reader) at(age int) *atAge {
	if r.ages[age] == nil {
		r.ages[age] = &atAge{}
	}
	return r.ages[age]
}

func ratio(pension, capital int64) float64 { return float64(pension) / float64(capital) }

func isConversion(pension, capital int64) bool {
	q := ratio(pension, capital)
	return q >= leastConversion && q <= mostConversion
}

// projections reads the values at retirement: from the rows of a table by age,
// and from rows that name one value.
func (r *reader) projections() {
	// What the rows of a table are about, when only its heading says it.
	about := struct{ capital, pension bool }{}
	for i, x := range r.rows {
		isPension := pension.MatchString(x.text) && !otherPension.MatchString(x.text)
		isCapital := savings.MatchString(x.text) && !partOnly.MatchString(x.text)
		if len(x.amounts) == 0 {
			if isPension || isCapital {
				about.capital, about.pension = isCapital, isPension
			}
			r.interest(x, isCapital)
			if conversion.MatchString(x.text) && len(x.percent) > 0 {
				r.at(ageOr(x.age)).rate = x.percent[len(x.percent)-1]
			}
			continue
		}
		r.interest(x, isCapital)
		if otherCase.MatchString(x.text) || otherPension.MatchString(x.text) && !isPension || partOnly.MatchString(x.text) || withoutInterest.MatchString(x.text) && !withInterest.MatchString(withoutInterest.ReplaceAllString(x.text, "")) {
			continue
		}
		planned := x.age != 0 || projected.MatchString(x.text)
		if !planned && !isPension {
			continue
		}
		a := r.at(ageOr(x.age))
		if conversion.MatchString(x.text) && len(x.percent) > 0 || x.age != 0 && len(x.percent) == 1 && x.percent[0] >= 300 {
			a.rate = x.percent[len(x.percent)-1]
		}
		if capital, yearly, ok := pairOf(x.amounts, a.rate); ok && (x.age != 0 || isPension || isCapital) {
			a.capital, a.pension = max(a.capital, capital), or(a.pension, yearly)
			continue
		}
		largest := slices.Max(x.amounts)
		switch {
		case isPension && !monthly.MatchString(x.text) && !r.monthlyBelow(i):
			a.pension = or(a.pension, largest)
		case isPension:
		case isCapital:
			a.capital = max(a.capital, largest)
		case x.age != 0 && about.pension && !about.capital:
			a.pension = or(a.pension, largest)
		case x.age != 0 && about.capital && !about.pension:
			a.capital = max(a.capital, largest)
		}
	}
}

// monthlyBelow: the row is the upper line of a label that goes on with "monthly".
func (r *reader) monthlyBelow(i int) bool {
	return i+1 < len(r.rows) && len(r.rows[i+1].amounts) == 0 && len(r.rows[i+1].text) < 30 && monthly.MatchString(r.rows[i+1].text)
}

func or(v, fallback int64) int64 {
	if v == 0 {
		return fallback
	}
	return v
}

func ageOr(age int) int {
	if age == 0 {
		return referenceAge
	}
	return age
}

// pairOf finds the savings and the yearly pension among the amounts of a row:
// the conversion rate tells which belong together, otherwise the largest savings
// and the largest pension that fits them.
func pairOf(amounts []int64, rateBps int64) (capital, yearly int64, ok bool) {
	for _, c := range amounts {
		for _, p := range amounts {
			if !isConversion(p, c) {
				continue
			}
			if rateBps > 0 {
				if diff := ratio(p, c)*10_000 - float64(rateBps); diff < -2 || diff > 2 {
					continue
				}
			}
			if c > capital || c == capital && p > yearly {
				capital, yearly, ok = c, p, true
			}
		}
	}
	if !ok && rateBps > 0 {
		return pairOf(amounts, 0)
	}
	return capital, yearly, ok
}

// interest reads the interest the certificate projects with.
func (r *reader) interest(x row, isCapital bool) {
	if r.out.InterestBps != nil || len(x.percent) == 0 || conversion.MatchString(x.text) || otherCase.MatchString(x.text) {
		return
	}
	most := int64(surelyInterestBps)
	if withInterest.MatchString(x.text) && (projected.MatchString(x.text) || isCapital && x.age != 0) {
		most = mostInterestBps
	} else if !calculated.MatchString(x.text) {
		return
	}
	// Two different rates, such as one for the part the law requires, are not one.
	if rate := x.percent[0]; rate <= most && !slices.ContainsFunc(x.percent, func(v int64) bool { return v != rate && v <= most }) {
		r.out.InterestBps = &rate
	}
}

// today reads the savings as of the certificate: the latest dated ones, then the
// largest without a date, then what the fund would pay on leaving.
func (r *reader) today() {
	for _, name := range []*regexp.Regexp{savings, leaving} {
		date, best := "", int64(0)
		for _, x := range r.rows {
			if len(x.amounts) == 0 || !name.MatchString(x.text) || x.age != 0 || projected.MatchString(x.text) || partOnly.MatchString(x.text) ||
				home.MatchString(x.text) || buyIn.MatchString(x.text) || pension.MatchString(x.text) {
				continue
			}
			on := ""
			if len(x.dates) > 0 {
				on = slices.Max(x.dates)
			}
			if v := x.amounts[len(x.amounts)-1]; on > date || on == date && v > best {
				date, best = on, v
			}
		}
		if best > 0 {
			r.out.Savings = &best
			return
		}
	}
}

func (r *reader) buyInAndHome() {
	sure := false
	for _, x := range r.rows {
		if len(x.amounts) == 0 {
			continue
		}
		v := x.amounts[len(x.amounts)-1]
		if v <= 0 {
			continue
		}
		switch {
		case home.MatchString(x.text):
			if withdrawn.MatchString(x.text) && !couldWithdraw.MatchString(x.text) && r.out.HomeWithdrawal == nil {
				r.out.HomeWithdrawal = &v
			}
		case buyIn.MatchString(x.text) && !otherBuyIn.MatchString(x.text):
			// The one called the limit counts, wherever it stands.
			if isLimit := limit.MatchString(x.text); r.out.MaxBuyIn == nil || isLimit && !sure {
				r.out.MaxBuyIn, sure = &v, isLimit
			}
		}
	}
}

// fill takes over what fits together.
func (r *reader) fill() {
	at := func(age int) (capital, yearly *int64) {
		a := r.ages[age]
		if a == nil {
			return nil, nil
		}
		if a.capital > 0 {
			capital = &a.capital
		}
		if a.pension > 0 && (a.capital == 0 || isConversion(a.pension, a.capital)) {
			yearly = &a.pension
		}
		return capital, yearly
	}
	r.out.Projected, r.out.YearlyPension = at(referenceAge)
	if r.out.Projected != nil && r.out.Savings != nil && *r.out.Projected < *r.out.Savings {
		r.out.Projected = nil
	}
	r.out.Early = []Early{}
	for age := firstAge; age < referenceAge; age++ {
		capital, yearly := at(age)
		if capital == nil || r.out.Projected != nil && (*capital > *r.out.Projected || (yearly == nil) != (r.out.YearlyPension == nil)) {
			continue
		}
		r.out.Early = append(r.out.Early, Early{age, *capital, yearly})
	}
}
