package pension

import (
	"context"
	"net/url"
	"reflect"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/pension/capitaltax"
)

func TestLumpSumTax(t *testing.T) {
	zurich, married := "ZH", true
	single := Profile{Canton: &zurich}
	in := Input{BirthMonth: "1980-05", Today: "2026-12-29", RetirementAge: 65}
	total := func(payout int64, married bool) int64 { return capitaltax.Of(payout, zurich, married).Total() }
	years := func(l *LumpSumTax) []int {
		out := []int{}
		for _, p := range l.Payouts {
			out = append(out, p.Year)
		}
		return out
	}
	both := Projection{LumpSum: 300_000_00, Pillar3aCapital: 100_000_00}

	t.Run("nothing to tax or no canton", func(t *testing.T) {
		unknown := "XX"
		for _, l := range []*LumpSumTax{lumpSumTaxOf(in, both, Profile{}), lumpSumTaxOf(in, both, Profile{Canton: &unknown}), lumpSumTaxOf(in, Projection{}, single)} {
			if l != nil {
				t.Errorf("got %+v", l)
			}
		}
	})

	t.Run("paid out in the same year", func(t *testing.T) {
		l := lumpSumTaxOf(in, both, single)
		want := total(400_000_00, false)
		if !reflect.DeepEqual(years(l), []int{2045}) || l.Tax != want || l.Net != 400_000_00-want || l.Married || l.Canton.Name != "Zurich" || l.RatesOf != capitaltax.Year {
			t.Errorf("got %+v", l)
		}
		p := l.Payouts[0]
		if p.PensionFund != 300_000_00 || p.Pillar3a != 100_000_00 || p.FederalTax+p.CantonalTax != want || p.Net != l.Net {
			t.Errorf("got %+v", p)
		}
		if apart := want - total(300_000_00, false) - total(100_000_00, false); apart <= 0 || l.SavedApart != apart {
			t.Errorf("saved apart %d, want %d", l.SavedApart, apart)
		}
	})

	t.Run("married", func(t *testing.T) {
		l := lumpSumTaxOf(in, both, Profile{Canton: &zurich, Married: &married})
		if !l.Married || l.Tax != total(400_000_00, true) || l.Tax >= total(400_000_00, false) {
			t.Errorf("got %+v", l)
		}
	})

	t.Run("pillar 3a later than an early retirement", func(t *testing.T) {
		early := in
		early.RetirementAge = 58
		l := lumpSumTaxOf(early, both, single)
		if !reflect.DeepEqual(years(l), []int{2038, 2040}) || l.Tax != total(300_000_00, false)+total(100_000_00, false) || l.SavedApart != 0 {
			t.Errorf("got %+v", l)
		}
	})

	t.Run("only pillar 3a", func(t *testing.T) {
		l := lumpSumTaxOf(in, Projection{Pillar3aCapital: 100_000_00}, single)
		if len(l.Payouts) != 1 || l.Payouts[0].PensionFund != 0 || l.Tax != total(100_000_00, false) || l.SavedApart != 0 {
			t.Errorf("got %+v", l)
		}
	})

	t.Run("no earlier year left", func(t *testing.T) {
		late := in
		late.Today = "2045-01-10"
		if l := lumpSumTaxOf(late, both, single); l.SavedApart != 0 {
			t.Errorf("got %+v", l)
		}
	})
}

func TestProfileCanton(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(db.Config{Path: ":memory:"})
	if err == nil {
		err = d.Migrate(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	previous := db.Use(d)
	t.Cleanup(func() { db.Use(previous); d.Close() })
	user, err := db.Insert(ctx, "users", db.Values{"username": "carol", "password_hash": "x", "role": "member"})
	if err != nil {
		t.Fatal(err)
	}

	save := func(fields url.Values) form.Errors {
		t.Helper()
		f := &form.Form{}
		for name, values := range fields {
			f.Add(name, values[0])
		}
		in, errors := ParseProfileForm(f)
		if len(errors) == 0 {
			if err := SaveProfile(ctx, user, in); err != nil {
				t.Fatal(err)
			}
		}
		return errors
	}
	expect := func(canton string, married *bool) {
		t.Helper()
		p, err := GetProfile(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Canton; (got == nil) != (canton == "") || got != nil && *got != canton {
			t.Errorf("canton %v, want %q", got, canton)
		}
		if !reflect.DeepEqual(p.Married, married) {
			t.Errorf("married %v, want %v", p.Married, married)
		}
	}
	yes, no := true, false
	base := func(more url.Values) url.Values {
		out := url.Values{"birthMonth": {"1980-05"}, "ahvSource": {"none"}}
		for k, v := range more {
			out[k] = v
		}
		return out
	}

	save(base(nil))
	expect("", nil)
	save(base(url.Values{"canton": {"BE"}, "married": {"yes"}}))
	expect("BE", &yes)
	// Released apps do not send them.
	save(base(url.Values{"monthlySpending": {"4000"}}))
	expect("BE", &yes)

	fund := "Fund"
	if _, err := SaveCertificate(ctx, user, CertificateInput{AccountName: &fund, AsOf: "2026-01-01", Savings: 100_000_00, Projected: 400_000_00, InterestBps: 125}); err != nil {
		t.Fatal(err)
	}
	page, err := Overview(ctx, user, "2026-12-29", Query{LumpBps: 5_000})
	if err != nil {
		t.Fatal(err)
	}
	if l := page.Projection.LumpSumTax; l == nil || l.Canton.Code != "BE" || !l.Married || l.Payouts[0].PensionFund != page.Projection.LumpSum || l.Tax <= 0 || len(page.Cantons) != 26 {
		t.Errorf("got %+v", l)
	}

	save(base(url.Values{"canton": {""}, "married": {"no"}}))
	expect("", &no)
	if errors := save(base(url.Values{"canton": {"XX"}, "married": {"maybe"}})); len(errors) != 2 {
		t.Errorf("got %+v", errors)
	}
}
