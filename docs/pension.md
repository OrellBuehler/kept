# Pension estimate

How Kept estimates a Swiss old-age pension (`src/lib/pension.ts`), and the law behind it. State:
amounts for 2027, looked up in December 2026. It is an estimate and gives no advice. The monthly
amounts are before tax; the tax on what is paid out once is estimated apart.

## Pension fund

A pension certificate names today's savings `G`, the projected savings at 65 with interest `K`, the
interest it projects with `i`, and the yearly pension `R`. It does not name the future credits, but
those numbers imply them. Kept spreads them the way the law weights them by age (BVG art. 16): 7 for
25 to 34, 10 for 35 to 44, 15 for 45 to 54, 18 for 55 to 65. The age is the calendar year minus the
year of birth. Over `n` years to 65, with `t` counting from 1:

```
c          = (K - G*(1+i)^n) / sum of w(t)*(1+i)^(n-t)
savings(r) = G*(1+r)^n + sum of c*w(t)*(1+r)^(n-t)
```

- `savings(i)` gives `K` back. The range uses an interest one point lower (not below zero) and one
  point higher. Parts of a year count by month; credits earn no interest in their own year (BVV 2
  art. 11).
- The conversion rate is `R / K`. The legal minimum of 6.8% covers the mandatory part of the savings
  only (BVG art. 14), so Kept never applies it to the whole balance.
- Early retirement needs the certificate's own values for an earlier age; Kept goes straight between
  them. Funds may allow it from 58 (BVV 2 art. 1i).
- A buy-in grows with the same interest and is converted at the same rate. What it buys cannot be
  taken as a lump sum for three years (BVG art. 79b).
- Lump sums and pillar 3a are spread evenly to age 90, without a return. Pillar 3a is paid out from
  60 at the earliest (BVV 3 art. 3).
- Until then pillar 3a grows by the average of the ordinary contributions of the last three years,
  without a return.
- The newest certificate of every pension account counts. Left out, and named on the page: an account
  whose balance is zero since its certificate (the money has moved), and one with money but no
  certificate. Archive the account of a fund you have left.

## AHV

The amount comes from an official projection the user types in, or from this rough estimate: scale 44
(AHVG art. 34) on the average yearly income `Y`, with the minimum pension `M` per month (1260 in 2025
and 2026, 1280 in 2027) and `44 - g` of 44 contribution years.

```
Y* = Y raised to the next step of 1.2*M above 12*M, at most 72*M
Y* up to 36*M:  0.74*M + 13/600*Y*
Y* above 36*M:  1.04*M +  8/600*Y*
```

It leaves out income splitting between spouses, child-raising credits, the revaluation of old
incomes and the cap for married couples (150% of the maximum pension). The 13th pension (AHVG
art. 34ter, paid in December from 2026) is spread over the year.

## Tax on one-off payouts

A lump sum of the pension fund and pillar 3a are taxed once, when they are paid out, apart from the
income. Kept estimates that tax (`server/internal/pension/capitaltax`) from the canton and whether
you are married.

- **Federal tax**: one fifth of the ordinary tariff (DBG art. 38), of 2026.
- **Canton and municipality**: the tariff of each canton's law for payouts, times the tax multiples
  of 2026 in its main town. Other municipalities take more or less. Church tax is left out.
- What is paid out in the same calendar year is added up. The pension fund pays at the retirement age,
  pillar 3a in the same year or, before 60, in the year you turn 60. The page says how much less the tax
  would be with pillar 3a in an earlier year.
- Not included: what a partner is paid out in the same year (most cantons add it), children, a part
  paid earlier in the year, and the withholding tax of people who live abroad.

The results were compared with published ones for 250'000, 500'000 and, where there are any,
1'000'000 francs, for a single person of 65 in the main town. 24 cantons agree within 6 francs. These
are less sure:

- **Lucerne**: no published result for 2026 was found. The estimate follows the law, which takes 1.4%
  in place of 1% until 2027 (StG § 259f).
- **Nidwalden**: 175 francs or less too high. The official list has a multiple of 2.35 for Stans, the
  published results were worked out with 2.30.
- **Ticino and Valais** tax a payout at the rate of the annuity it would buy, which depends on the age.
  The share used here fits the published results at 65, so it is less exact at other ages. For Ticino the
  federal sheet names 3% as the least rate, but the published results fit a rate from 2% to 3%, which is used.
- **Married couples**: worked out from the law, with a few cases checked by hand.

The rates need a look every year: the constant `Year` in `capitaltax.go` is the year they are of.

## Reading a certificate

"Fill in from a PDF" reads the text of a certificate on your server (`pension/certtext`). It looks for
the names funds use for the same numbers in German, French, Italian and English, and for the table of
earlier ages; it knows no fund by name. What it does not find or what is unclear stays empty. Nothing is
stored until you save the form, and the PDF is not kept. A scan without a text layer cannot be read.
In the apps you can also photograph or scan the certificate: the phone recognises the text.

## Sources

- [Amounts for 2027](https://www.bsv.admin.ch/dam/de/sd-web/7b0mzel2zpRw/d_neue-Betraege-2027_bf.pdf)
- [BVG](https://www.fedlex.admin.ch/eli/cc/1983/797_797_797/de),
  [BVV 2](https://www.fedlex.admin.ch/eli/cc/1984/543_543_543/de)
- [AHVG](https://www.fedlex.admin.ch/eli/cc/63/837_843_843/de),
  [AHVV](https://www.fedlex.admin.ch/eli/cc/63/1185_1183_1185/de)
- [Old-age pensions, leaflet 3.01](https://www.ahv-iv.ch/p/3.01.d)
- Tax on payouts, all of the Federal Tax Administration:
  [the rule of each canton](https://www.estv2.admin.ch/stp/sm/kapitalleistungen-saeulen-de-fr.pdf),
  the tariffs of the laws (one sheet per canton, such as
  [Zurich](https://www.estv2.admin.ch/stp/kb/zh-de.pdf)),
  [the tax multiples](https://www.estv2.admin.ch/stp/ds/d-vermoegenssteuer-np-de.pdf) (section 7.1.4) and
  [the federal tariff of 2026](https://www.estv.admin.ch/dam/de/sd-web/vFK3ntWLQ4s4/2-215-D-2025-d.pdf)
- [Tariff of Geneva](https://silgeneve.ch/legis/program/books/RSG/pdf/rsg_d3_08p05.pdf),
  [tariff of Vaud](https://www.vd.ch/fileadmin/user_upload/organisation/dfin/aci/fichiers_pdf/Bar%C3%A8mes_Revenu_2026.pdf)
- Published results to compare with: [trust-fin.ch](https://trust-fin.ch), [geldfuchs.ch](https://geldfuchs.ch)
  (2026), [vemo.ch](https://vemo.ch) and [schwiizerfranke.com](https://schwiizerfranke.com) (2025, Valais)
