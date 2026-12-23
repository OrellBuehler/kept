# Pension estimate

How Kept estimates a Swiss old-age pension (`src/lib/pension.ts`), and the law behind it. State:
amounts for 2027, looked up in December 2026. It is an estimate before tax and gives no advice.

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

## Sources

- [Amounts for 2027](https://www.bsv.admin.ch/dam/de/sd-web/7b0mzel2zpRw/d_neue-Betraege-2027_bf.pdf)
- [BVG](https://www.fedlex.admin.ch/eli/cc/1983/797_797_797/de),
  [BVV 2](https://www.fedlex.admin.ch/eli/cc/1984/543_543_543/de)
- [AHVG](https://www.fedlex.admin.ch/eli/cc/63/837_843_843/de),
  [AHVV](https://www.fedlex.admin.ch/eli/cc/63/1185_1183_1185/de)
- [Old-age pensions, leaflet 3.01](https://www.ahv-iv.ch/p/3.01.d)
