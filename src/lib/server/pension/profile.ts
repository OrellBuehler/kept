import { eq } from "drizzle-orm";
import type { PensionProfileView } from "$lib/pension-types";
import { diff, recordUpdate } from "$lib/server/audit/record";
import { pick, PENSION_PROFILE_FIELDS } from "$lib/server/audit/snapshots";
import {
  first,
  getDB,
  pensionProfiles,
  transaction,
  type DB,
} from "$lib/server/db";
import { ledgerLock } from "$lib/server/ledger/lock";
import type { ProfileInput } from "./schemas";

/** What an unanswered "You" looks like. */
const EMPTY_PROFILE: PensionProfileView = {
  birthMonth: null,
  ahvSource: null,
  ahvMonthly: null,
  ahvIncome: null,
  ahvMissingYears: 0,
  monthlySpending: null,
};

async function findProfile(conn: Pick<DB, "select">, userId: string) {
  return await first(
    conn
      .select()
      .from(pensionProfiles)
      .where(eq(pensionProfiles.userId, userId))
      .limit(1),
  );
}

export async function getProfile(userId: string): Promise<PensionProfileView> {
  const row = await findProfile(getDB(), userId);
  if (!row) return { ...EMPTY_PROFILE };
  return {
    birthMonth: row.birthMonth,
    ahvSource: row.ahvSource,
    ahvMonthly: row.ahvMonthly,
    ahvIncome: row.ahvIncome,
    ahvMissingYears: row.ahvMissingYears,
    monthlySpending: row.monthlySpending,
  };
}

export async function birthMonthInTx(
  tx: Pick<DB, "select">,
  userId: string,
): Promise<string | null> {
  return (await findProfile(tx, userId))?.birthMonth ?? null;
}

export async function saveProfile(
  userId: string,
  input: ProfileInput,
): Promise<void> {
  await transaction(
    async (tx) => {
      const current = await findProfile(tx, userId);
      const before = pick(current ?? EMPTY_PROFILE, PENSION_PROFILE_FIELDS);
      const after = pick(input, PENSION_PROFILE_FIELDS);
      if (!diff(before, after)) return;
      let id: string;
      if (current) {
        id = current.id;
        await tx
          .update(pensionProfiles)
          .set(input)
          .where(eq(pensionProfiles.userId, userId));
      } else {
        id = (await first(
          tx
            .insert(pensionProfiles)
            .values({ ...input, userId })
            .returning({ id: pensionProfiles.id }),
        ))!.id;
      }
      await recordUpdate(
        { userId, action: "pension_profile.update", entityId: id },
        before,
        after,
      );
    },
    { lock: ledgerLock(userId) },
  );
}
