import { and, asc, eq } from "drizzle-orm";
import type { Minor } from "$lib/money";
import type { Pillar3aDeduction } from "$lib/pillar-3a-types";
import { recordUpdate } from "$lib/server/audit/record";
import {
  first,
  getDB,
  pillar3aYears,
  transaction,
  type DB,
} from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import type { Pillar3aYearSetting } from "$lib/pillar-3a";
import type { YearSettingInput } from "./schemas";

export interface YearSettingView extends Pillar3aYearSetting {
  deduction: Pillar3aDeduction;
  earnedIncome: Minor | null;
}

function yearSettingsQuery(conn: Pick<DB, "select">, userId: string) {
  return conn
    .select({
      year: pillar3aYears.year,
      deduction: pillar3aYears.deduction,
      earnedIncome: pillar3aYears.earnedIncome,
    })
    .from(pillar3aYears)
    .where(eq(pillar3aYears.userId, userId))
    .orderBy(asc(pillar3aYears.year));
}

/** Explicitly stored settings, oldest first (see `settingFor` for the fallback). */
export async function listYearSettings(
  userId: string,
): Promise<YearSettingView[]> {
  return await yearSettingsQuery(getDB(), userId);
}

/** `listYearSettings` on a transaction you already hold. */
export async function listYearSettingsInTx(
  tx: Pick<DB, "select">,
  userId: string,
): Promise<YearSettingView[]> {
  return await yearSettingsQuery(tx, userId);
}

/** Sets the deduction type (and, for the large deduction, the earned income) of a year. */
export async function setYearSetting(
  userId: string,
  input: YearSettingInput,
): Promise<YearSettingView> {
  return await transaction(
    async (tx) => {
      const previous = await first(
        tx
          .select({
            deduction: pillar3aYears.deduction,
            earnedIncome: pillar3aYears.earnedIncome,
          })
          .from(pillar3aYears)
          .where(
            and(
              eq(pillar3aYears.userId, userId),
              eq(pillar3aYears.year, input.year),
            ),
          )
          .limit(1),
      );
      const saved = (await first(
        tx
          .insert(pillar3aYears)
          .values({ userId, ...input })
          .onConflictDoUpdate({
            target: [pillar3aYears.userId, pillar3aYears.year],
            set: {
              deduction: input.deduction,
              earnedIncome: input.earnedIncome,
              updatedAt: new Date(),
            },
          })
          .returning({
            id: pillar3aYears.id,
            year: pillar3aYears.year,
            deduction: pillar3aYears.deduction,
            earnedIncome: pillar3aYears.earnedIncome,
          }),
      ))!;
      await recordUpdate(
        {
          userId,
          action: "pillar3a_year.update",
          entityId: saved.id,
          summary: `Year ${saved.year}`,
        },
        {
          deduction: previous?.deduction ?? null,
          earnedIncome: previous?.earnedIncome ?? null,
        },
        { deduction: saved.deduction, earnedIncome: saved.earnedIncome },
      );
      return {
        year: saved.year,
        deduction: saved.deduction,
        earnedIncome: saved.earnedIncome,
      };
    },
    { lock: ledgerLock(userId) },
  );
}
