package pension

import "github.com/OrellBuehler/kept/server/internal/pension/capitaltax"

// Payout is what is paid out once within a calendar year and the tax on it.
type Payout struct {
	Year        int   `json:"year"`
	PensionFund int64 `json:"pensionFund"`
	Pillar3a    int64 `json:"pillar3a"`
	FederalTax  int64 `json:"federalTax"`
	// CantonalTax includes the tax of the municipality.
	CantonalTax int64 `json:"cantonalTax"`
	// Net is what is left after the tax.
	Net int64 `json:"net"`
}

type LumpSumTax struct {
	Canton  capitaltax.Canton `json:"canton"`
	Married bool              `json:"married"`
	// RatesOf is the tax year of the rates.
	RatesOf int `json:"ratesOf"`
	// Payouts are one a year, the earliest first.
	Payouts []Payout `json:"payouts"`
	Tax     int64    `json:"tax"`
	Net     int64    `json:"net"`
	// SavedApart is how much less tax there would be with pillar 3a paid out in
	// an earlier year than the pension fund; 0 when that is not possible.
	SavedApart int64 `json:"savedApart"`
}

// lumpSumTaxOf adds up what is paid out in the same calendar year, as the tax
// office does.
func lumpSumTaxOf(in Input, p Projection, profile Profile) *LumpSumTax {
	if profile.Canton == nil || p.LumpSum <= 0 && p.Pillar3aCapital <= 0 {
		return nil
	}
	canton, known := capitaltax.CantonOf(*profile.Canton)
	if !known {
		return nil
	}
	out := &LumpSumTax{Canton: canton, Married: profile.Married != nil && *profile.Married, RatesOf: capitaltax.Year}
	tax := func(payout int64) capitaltax.Tax { return capitaltax.Of(payout, out.Canton.Code, out.Married) }

	birth := birthIndex(in.BirthMonth)
	start := startAt(birth, in.RetirementAge)
	first := startAt(birth, Pillar3aAge)
	fundYear, pillar3aYear := start/12, max(start, first)/12
	payouts := []Payout{{Year: fundYear, PensionFund: max(0, p.LumpSum)}}
	if pillar3aYear == fundYear {
		payouts[0].Pillar3a = max(0, p.Pillar3aCapital)
	} else {
		payouts = append(payouts, Payout{Year: pillar3aYear, Pillar3a: max(0, p.Pillar3aCapital)})
	}
	for _, payout := range payouts {
		paid := payout.PensionFund + payout.Pillar3a
		if paid == 0 {
			continue
		}
		t := tax(paid)
		payout.FederalTax, payout.CantonalTax, payout.Net = t.Federal, t.Cantonal, paid-t.Total()
		out.Payouts = append(out.Payouts, payout)
		out.Tax += t.Total()
		out.Net += payout.Net
	}
	together := out.Payouts[0]
	if together.PensionFund > 0 && together.Pillar3a > 0 && max(dateIndex(in.Today), first)/12 < fundYear {
		out.SavedApart = max(0, out.Tax-tax(together.PensionFund).Total()-tax(together.Pillar3a).Total())
	}
	return out
}
