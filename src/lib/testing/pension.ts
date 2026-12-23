import { minor } from "$lib/money";
import type { CertificateInput, ProfileInput } from "$lib/server/pension";
import { seedAccount } from "./ledger";

export async function seedPensionAccount(
  userId: string,
  over: Parameters<typeof seedAccount>[1] = {},
) {
  return await seedAccount(userId, {
    name: "Pension Fund",
    type: "pension",
    ...over,
  });
}

export const certificateInput = (
  accountId: string,
  over: Partial<CertificateInput> = {},
): CertificateInput => ({
  id: null,
  accountId,
  accountName: null,
  asOf: "2026-01-01",
  savings: minor(10_000_000),
  projected: minor(40_000_000),
  interestBps: 125,
  yearlyPension: minor(2_000_000),
  maxBuyIn: null,
  homeWithdrawal: null,
  early: [],
  ...over,
});

export const profileInput = (
  over: Partial<ProfileInput> = {},
): ProfileInput => ({
  birthMonth: "1985-04",
  ahvSource: "amount",
  ahvMonthly: minor(200_000),
  ahvIncome: null,
  ahvMissingYears: 0,
  monthlySpending: null,
  ...over,
});
