import { and, asc, desc, eq, ne } from "drizzle-orm";
import { FULL_SHARE_BPS, minor } from "$lib/money";
import {
  certificateProblem,
  PENSION_CURRENCY,
  type CertificateProblem,
  type EarlyRetirement,
  type PensionCertificate,
} from "$lib/pension";
import {
  CERTIFICATE_PROBLEMS,
  type PensionCertificateView,
} from "$lib/pension-types";
import { recordChange, recordUpdate } from "$lib/server/audit/record";
import { certificateSnapshot, datedSummary } from "$lib/server/audit/snapshots";
import {
  accounts,
  balanceSnapshots,
  first,
  getDB,
  isUniqueViolationOn,
  pensionCertificates,
  pensionEarlyValues,
  transaction,
  type DB,
  type UniqueTarget,
} from "$lib/server/db";
import { createAccount } from "$lib/server/ledger/accounts";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { ledgerLock } from "$lib/server/ledger/lock";
import { createSnapshot, deleteSnapshot } from "$lib/server/ledger/snapshots";
import { birthMonthInTx } from "./profile";
import type { CertificateInput } from "./schemas";

type Reader = Pick<DB, "select">;
type Writer = Pick<DB, "select" | "insert" | "delete">;

/** A certificate as it is stored: its row, its early values and its account's name. */
export interface StoredCertificate {
  row: typeof pensionCertificates.$inferSelect;
  early: EarlyRetirement[];
  accountName: string;
}

const certificateUnique: UniqueTarget = {
  constraint: "pension_certificates_account_date_uq",
  table: "pension_certificates",
  columns: ["account_id", "as_of"],
};

export const certificateDateTaken = () =>
  new LedgerError(
    "conflict",
    "This account already has a certificate of this date.",
    "asOf",
  );

const PROBLEM_FIELDS: Record<CertificateProblem, string> = {
  projected_too_low: "projected",
  after_retirement: "asOf",
  early_too_high: "earlyCapital",
};

/** `certificateProblem`; without a birth month only what does not depend on the age. */
export function problemOf(
  certificate: PensionCertificate,
  birthMonth: string | null,
): CertificateProblem | null {
  if (birthMonth !== null) return certificateProblem(certificate, birthMonth);
  // Somebody of about 40 and no interest: nothing is left that the age changes.
  return certificateProblem(
    { ...certificate, interestBps: 0 },
    `${Number(certificate.asOf.slice(0, 4)) - 40}-01`,
  );
}

const certificateColumns = {
  row: pensionCertificates,
  accountName: accounts.name,
};

const earlyColumns = {
  certificateId: pensionEarlyValues.certificateId,
  age: pensionEarlyValues.age,
  capital: pensionEarlyValues.capital,
  yearlyPension: pensionEarlyValues.yearlyPension,
};

const toEarly = (e: EarlyRetirement): EarlyRetirement => ({
  age: e.age,
  capital: e.capital,
  yearlyPension: e.yearlyPension,
});

export async function findCertificateInTx(
  tx: Reader,
  userId: string,
  id: string,
): Promise<StoredCertificate | undefined> {
  const found = await first(
    tx
      .select(certificateColumns)
      .from(pensionCertificates)
      .innerJoin(accounts, eq(accounts.id, pensionCertificates.accountId))
      .where(
        and(
          eq(pensionCertificates.userId, userId),
          eq(pensionCertificates.id, id),
        ),
      )
      .limit(1),
  );
  if (!found) return undefined;
  const early = await tx
    .select(earlyColumns)
    .from(pensionEarlyValues)
    .where(
      and(
        eq(pensionEarlyValues.userId, userId),
        eq(pensionEarlyValues.certificateId, id),
      ),
    )
    .orderBy(asc(pensionEarlyValues.age));
  return { ...found, early: early.map(toEarly) };
}

/** All of the user's certificates, newest first. */
export async function listCertificates(
  userId: string,
  birthMonth: string | null,
): Promise<PensionCertificateView[]> {
  const db = getDB();
  const rows = await db
    .select(certificateColumns)
    .from(pensionCertificates)
    .innerJoin(accounts, eq(accounts.id, pensionCertificates.accountId))
    .where(
      and(eq(pensionCertificates.userId, userId), eq(accounts.userId, userId)),
    )
    .orderBy(
      desc(pensionCertificates.asOf),
      asc(accounts.name),
      asc(pensionCertificates.id),
    );
  const early = new Map<string, EarlyRetirement[]>();
  for (const e of await db
    .select(earlyColumns)
    .from(pensionEarlyValues)
    .where(eq(pensionEarlyValues.userId, userId))
    .orderBy(
      asc(pensionEarlyValues.certificateId),
      asc(pensionEarlyValues.age),
    )) {
    const list = early.get(e.certificateId) ?? [];
    list.push(toEarly(e));
    early.set(e.certificateId, list);
  }
  return rows.map(({ row, accountName }) => {
    const values = {
      asOf: row.asOf,
      savings: row.savings,
      projected: row.projected,
      interestBps: row.interestBps,
      yearlyPension: row.yearlyPension,
      early: early.get(row.id) ?? [],
    };
    return {
      id: row.id,
      accountId: row.accountId,
      accountName,
      ...values,
      maxBuyIn: row.maxBuyIn,
      homeWithdrawal: row.homeWithdrawal,
      problem: problemOf(values, birthMonth),
    };
  });
}

/** Certificates belong to the user's own pension accounts in CHF. */
export async function requirePensionAccountInTx(
  tx: Reader,
  userId: string,
  accountId: string,
): Promise<void> {
  const account = await first(
    tx
      .select({ type: accounts.type, currency: accounts.currency })
      .from(accounts)
      .where(and(eq(accounts.userId, userId), eq(accounts.id, accountId)))
      .limit(1),
  );
  if (!account) throw notFound("Account");
  if (account.type !== "pension" || account.currency !== PENSION_CURRENCY) {
    throw new LedgerError(
      "invalid",
      "Choose a pension account in CHF.",
      "accountId",
    );
  }
}

export async function assertDateFreeInTx(
  tx: Reader,
  userId: string,
  accountId: string,
  asOf: string,
  exceptId: string | null,
): Promise<void> {
  const taken = await first(
    tx
      .select({ id: pensionCertificates.id })
      .from(pensionCertificates)
      .where(
        and(
          eq(pensionCertificates.userId, userId),
          eq(pensionCertificates.accountId, accountId),
          eq(pensionCertificates.asOf, asOf),
          exceptId === null ? undefined : ne(pensionCertificates.id, exceptId),
        ),
      )
      .limit(1),
  );
  if (taken) throw certificateDateTaken();
}

export async function replaceEarlyInTx(
  tx: Writer,
  userId: string,
  certificateId: string,
  early: readonly EarlyRetirement[],
): Promise<void> {
  await tx
    .delete(pensionEarlyValues)
    .where(
      and(
        eq(pensionEarlyValues.userId, userId),
        eq(pensionEarlyValues.certificateId, certificateId),
      ),
    );
  if (early.length === 0) return;
  await tx
    .insert(pensionEarlyValues)
    .values(early.map((e) => ({ userId, certificateId, ...toEarly(e) })));
}

async function createPensionAccount(
  userId: string,
  name: string,
): Promise<string> {
  const account = await createAccount(userId, {
    institutionId: null,
    name,
    type: "pension",
    currency: PENSION_CURRENCY,
    iban: null,
    contractNumber: null,
    depositIban: null,
    openingBalance: minor(0),
    openingDate: null,
    noticeMonths: null,
    freeWithdrawal: null,
    freeWithdrawalPeriod: null,
    shareBps: FULL_SHARE_BPS,
    sharedWith: null,
    sortOrder: null,
    fillFromTransfers: false,
    tradesMoveCash: false,
  });
  return account.id;
}

const BALANCE_NOTE = "From the pension certificate";

/** What a certificate says about the balance of its account. */
type CertificateBalance = Pick<
  StoredCertificate["row"],
  "accountId" | "asOf" | "savings"
>;

async function balancesOn(
  tx: Reader,
  userId: string,
  { accountId, asOf }: CertificateBalance,
) {
  return await tx
    .select({
      id: balanceSnapshots.id,
      source: balanceSnapshots.source,
      amount: balanceSnapshots.amount,
      note: balanceSnapshots.note,
    })
    .from(balanceSnapshots)
    .where(
      and(
        eq(balanceSnapshots.userId, userId),
        eq(balanceSnapshots.accountId, accountId),
        eq(balanceSnapshots.date, asOf),
      ),
    );
}

/**
 * Records the savings as the account's balance of that day when it has none.
 * The balance an earlier version of the certificate recorded moves along; one
 * the user entered or changed stays. True when the account keeps a different
 * one.
 */
async function recordBalanceInTx(
  tx: Reader,
  userId: string,
  before: CertificateBalance | null,
  after: CertificateBalance,
): Promise<boolean> {
  const corrected =
    before !== null &&
    (before.accountId !== after.accountId ||
      before.asOf !== after.asOf ||
      before.savings !== after.savings);
  if (corrected) {
    const own = (await balancesOn(tx, userId, before)).find(
      (s) =>
        s.source === "manual" &&
        s.amount === before.savings &&
        s.note === BALANCE_NOTE,
    );
    if (own) await deleteSnapshot(userId, own.id);
  }
  const stored = await balancesOn(tx, userId, after);
  // As in the balances: a balance typed by hand wins over an imported one.
  const counted = stored.find((s) => s.source === "manual") ?? stored[0];
  if (counted) return counted.amount !== after.savings;
  await createSnapshot(userId, after.accountId, {
    date: after.asOf,
    amount: after.savings,
    note: BALANCE_NOTE,
  });
  return false;
}

export interface SavedCertificate {
  certificateId: string;
  accountId: string;
  /** The account had another balance on that day, which stays. */
  balanceKept: boolean;
}

/** Creates a certificate or replaces the one of `input.id`, early values included. */
export async function saveCertificate(
  userId: string,
  input: CertificateInput,
): Promise<SavedCertificate> {
  try {
    return await transaction(
      async (tx) => {
        const before =
          input.id === null
            ? null
            : await findCertificateInTx(tx, userId, input.id);
        if (before === undefined) throw notFound("Certificate");
        const problem = problemOf(input, await birthMonthInTx(tx, userId));
        if (problem) {
          throw new LedgerError(
            "invalid",
            CERTIFICATE_PROBLEMS[problem],
            PROBLEM_FIELDS[problem],
          );
        }
        const accountId =
          input.accountId ??
          (await createPensionAccount(userId, input.accountName!));
        await requirePensionAccountInTx(tx, userId, accountId);
        await assertDateFreeInTx(tx, userId, accountId, input.asOf, input.id);
        const values = {
          accountId,
          asOf: input.asOf,
          savings: input.savings,
          projected: input.projected,
          interestBps: input.interestBps,
          yearlyPension: input.yearlyPension,
          maxBuyIn: input.maxBuyIn,
          homeWithdrawal: input.homeWithdrawal,
        };
        let certificateId: string;
        if (before) {
          certificateId = before.row.id;
          await tx
            .update(pensionCertificates)
            .set(values)
            .where(
              and(
                eq(pensionCertificates.userId, userId),
                eq(pensionCertificates.id, certificateId),
              ),
            );
        } else {
          certificateId = (await first(
            tx
              .insert(pensionCertificates)
              .values({ ...values, userId })
              .returning({ id: pensionCertificates.id }),
          ))!.id;
        }
        await replaceEarlyInTx(tx, userId, certificateId, input.early);
        const balanceKept = await recordBalanceInTx(
          tx,
          userId,
          before?.row ?? null,
          values,
        );

        const after = (await findCertificateInTx(tx, userId, certificateId))!;
        const entry = {
          userId,
          entityId: certificateId,
          summary: datedSummary(after.accountName, after.row.asOf),
        };
        const fields = certificateSnapshot(after.row, after.early);
        if (before) {
          await recordUpdate(
            { ...entry, action: "pension_certificate.update" },
            certificateSnapshot(before.row, before.early),
            fields,
          );
        } else {
          await recordChange({
            ...entry,
            action: "pension_certificate.create",
            after: fields,
          });
        }
        return { certificateId, accountId, balanceKept };
      },
      { lock: ledgerLock(userId) },
    );
  } catch (err) {
    if (isUniqueViolationOn(err, certificateUnique)) {
      throw certificateDateTaken();
    }
    throw err;
  }
}

/** The early values cascade with the row. */
export async function removeCertificateInTx(
  tx: Pick<DB, "delete">,
  userId: string,
  id: string,
): Promise<void> {
  await tx
    .delete(pensionCertificates)
    .where(
      and(
        eq(pensionCertificates.userId, userId),
        eq(pensionCertificates.id, id),
      ),
    );
}

/** The balance the certificate recorded stays on the account. */
export async function deleteCertificate(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(
    async (tx) => {
      const found = await findCertificateInTx(tx, userId, id);
      if (!found) throw notFound("Certificate");
      await removeCertificateInTx(tx, userId, id);
      await recordChange({
        userId,
        action: "pension_certificate.delete",
        entityId: id,
        summary: datedSummary(found.accountName, found.row.asOf),
        before: {
          ...certificateSnapshot(found.row, found.early),
          createdAt: found.row.createdAt.getTime(),
        },
      });
    },
    { lock: ledgerLock(userId) },
  );
}
