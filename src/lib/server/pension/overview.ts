import { and, eq, min } from "drizzle-orm";
import { minor, type Minor } from "$lib/money";
import {
  ahvYear,
  estimateAhvMonthly,
  PENSION_CURRENCY,
  REFERENCE_AGE,
  retirementAges,
} from "$lib/pension";
import {
  pensionProjection,
  pensionScenarioInput,
  type PensionCertificateView,
  type PensionInputView,
  type PensionMissing,
  type PensionPageData,
  type PensionProfileView,
  type PensionScenario,
  type PensionUncountedView,
} from "$lib/pension-types";
import { addMonths } from "$lib/server/dashboard/dates";
import { monthSummary } from "$lib/server/dashboard/month";
import { first, getDB, transactions } from "$lib/server/db";
import { listAccounts } from "$lib/server/ledger/accounts";
import { listContributions } from "$lib/server/pillar3a/contributions";
import { listCertificates } from "./certificates";
import { getProfile } from "./profile";
import type { PensionQuery } from "./schemas";

const SPENDING_MONTHS = 12;
const MIN_SPENDING_MONTHS = 3;
/** A history that begins this early in a month has that month whole enough. */
const LATEST_FIRST_DAY = 7;
const PILLAR_3A_YEARS = 3;

/**
 * The user's average monthly spending in CHF over the last 12 full months that
 * have payments, counted as on the dashboard (own transfers and pillar 3a left
 * out, shared accounts at the user's share). Null with fewer than three.
 */
async function averageSpending(
  userId: string,
  today: string,
): Promise<Minor | null> {
  const history = await first(
    getDB()
      .select({ from: min(transactions.bookingDate) })
      .from(transactions)
      .where(
        and(
          eq(transactions.userId, userId),
          eq(transactions.currency, PENSION_CURRENCY),
        ),
      )
      .limit(1),
  );
  if (!history?.from) return null;
  const startMonth =
    Number(history.from.slice(8)) <= LATEST_FIRST_DAY
      ? history.from.slice(0, 7)
      : addMonths(`${history.from.slice(0, 7)}-01`, 1).slice(0, 7);
  const thisMonth = `${today.slice(0, 7)}-01`;
  let months = 0;
  let spent = 0;
  // Each summary covers a month and the one before it.
  for (let back = 1; back < SPENDING_MONTHS; back += 2) {
    const summary = await monthSummary(userId, {
      month: addMonths(thisMonth, -back).slice(0, 7),
      basis: "share",
    });
    for (const [month, totals] of [
      [summary.month, summary.totals],
      [summary.previousMonth, summary.previousTotals],
    ] as const) {
      const chf = totals.find((t) => t.currency === PENSION_CURRENCY);
      if (month < startMonth || !chf || (!chf.income && !chf.expenses)) {
        continue;
      }
      months++;
      spent += chf.expenses;
    }
  }
  if (months < MIN_SPENDING_MONTHS || spent === 0) return null;
  return minor(Math.round(spent / months));
}

/**
 * The average of the ordinary contributions of the last three full years,
 * counted from the first year that had any; 0 without.
 */
async function yearlyPillar3a(userId: string, today: string): Promise<Minor> {
  const thisYear = Number(today.slice(0, 4));
  const ordinary = (await listContributions(userId)).filter(
    (c) => c.kind === "ordinary" && c.year < thisYear,
  );
  const recent = ordinary.filter((c) => c.year >= thisYear - PILLAR_3A_YEARS);
  if (recent.length === 0) return minor(0);
  const from = Math.max(
    thisYear - PILLAR_3A_YEARS,
    Math.min(...ordinary.map((c) => c.year)),
  );
  const paid = recent.reduce((sum, c) => sum + c.amount, 0);
  return minor(Math.round(paid / (thisYear - from)));
}

function ahvOf(
  profile: PensionProfileView,
  today: string,
): PensionPageData["ahv"] {
  switch (profile.ahvSource) {
    case "none":
      return { monthly: minor(0), unconfirmed: false };
    case "amount":
      return profile.ahvMonthly === null
        ? null
        : { monthly: profile.ahvMonthly, unconfirmed: false };
    case "estimate": {
      if (profile.ahvIncome === null) return null;
      const year = Number(today.slice(0, 4));
      return {
        monthly: estimateAhvMonthly(
          profile.ahvIncome,
          profile.ahvMissingYears,
          year,
        ),
        unconfirmed: ahvYear(year).unconfirmed,
      };
    }
    default:
      return null;
  }
}

/** Everything the pension page shows, with the estimate for the query's choice. */
export async function pensionOverview(
  userId: string,
  today: string,
  query: PensionQuery,
): Promise<PensionPageData> {
  const profile = await getProfile(userId);
  const accounts = await listAccounts(userId, today);
  const pensionAccounts = accounts.filter(
    (a) => a.type === "pension" && a.currency === PENSION_CURRENCY,
  );
  const certificates = await listCertificates(userId, profile.birthMonth);
  const current: PensionCertificateView[] = [];
  const uncounted: PensionUncountedView[] = [];
  for (const account of pensionAccounts.filter((a) => !a.archived)) {
    // The list is newest first, so the first of an account is its newest.
    const newest = certificates.find((c) => c.accountId === account.id);
    const left = { accountId: account.id, name: account.name };
    if (!newest) {
      if (account.balance !== 0) {
        uncounted.push({ ...left, reason: "no_certificate" });
      }
    } else if (
      account.balance === 0 &&
      newest.savings > 0 &&
      newest.asOf <= today
    ) {
      uncounted.push({ ...left, reason: "empty" });
    } else {
      current.push(newest);
    }
  }
  const funds = current.map((c) => ({
    accountId: c.accountId,
    asOf: c.asOf,
    savings: c.savings,
    projected: c.projected,
    interestBps: c.interestBps,
    yearlyPension: c.yearlyPension,
    early: c.early,
    homeWithdrawal: c.homeWithdrawal,
    buyIn: minor(0),
  }));

  let spending: PensionPageData["spending"] = null;
  if (profile.monthlySpending !== null) {
    spending = { monthly: profile.monthlySpending, own: true };
  } else {
    const average = await averageSpending(userId, today);
    if (average !== null) spending = { monthly: average, own: false };
  }
  const pillar3a = {
    value: minor(
      accounts
        .filter((a) => a.type === "pillar_3a" && !a.archived)
        .reduce((sum, a) => sum + a.balance, 0),
    ),
    yearly: await yearlyPillar3a(userId, today),
  };
  const ahv = ahvOf(profile, today);
  const ages =
    profile.birthMonth === null
      ? []
      : retirementAges(funds, profile.birthMonth, today);
  const input: PensionInputView | null =
    profile.birthMonth === null || ahv === null
      ? null
      : {
          birthMonth: profile.birthMonth,
          today,
          retirementAge: REFERENCE_AGE,
          funds,
          lumpSumBps: 0,
          ahvMonthly: ahv.monthly,
          pillar3a,
        };

  // With several funds the buy-in goes where the certificate allows the most.
  const buyInTo = current
    .filter((c) => (c.maxBuyIn ?? 0) > 0)
    .sort((a, b) => b.maxBuyIn! - a.maxBuyIn!)[0];
  const scenario: PensionScenario = {
    age:
      query.age !== null && ages.includes(query.age)
        ? query.age
        : REFERENCE_AGE,
    lumpBps: query.lumpBps,
    buyIn: minor(Math.min(query.buyIn, buyInTo?.maxBuyIn ?? 0)),
    maxBuyIn: buyInTo?.maxBuyIn ?? null,
    buyInAccountId: buyInTo?.accountId ?? null,
  };

  const missing: PensionMissing[] = [];
  if (current.length === 0) missing.push("certificate");
  if (profile.birthMonth === null) missing.push("birthMonth");
  if (ahv === null) missing.push("ahv");

  return {
    today,
    profile,
    accounts: pensionAccounts.map((a) => ({
      id: a.id,
      name: a.name,
      archived: a.archived,
    })),
    certificates,
    current: current.map((c) => c.id),
    uncounted,
    spending,
    pillar3a,
    ahv,
    ages,
    input,
    scenario,
    projection:
      input && pensionProjection(pensionScenarioInput(input, scenario)),
    missing,
  };
}
