import { randomBytes } from "node:crypto";
import { and, asc, desc, eq } from "drizzle-orm";
import { isSpendingAccount } from "$lib/ledger-types";
import { isQrIban, isValidIban, normalizeIban } from "$lib/iban";
import type { Minor } from "$lib/money";
import { isValidQrr, isValidScor } from "$lib/references";
import {
  accounts,
  first,
  getDB,
  institutions,
  paymentFileItems,
  paymentFiles,
  transaction,
} from "$lib/server/db";
import { recordChange } from "$lib/server/audit/record";
import { paymentFileSnapshot } from "$lib/server/audit/snapshots";
import { billSummary, billsLock } from "$lib/server/bills/bills";
import { billViews, type BillWithStatus } from "$lib/server/bills/status";
import { previewMatching } from "$lib/server/bills/suggestions";
import { listAccountSettings } from "$lib/server/forecast/settings";
import { describeError } from "$lib/server/errors";
import { LedgerError, notFound } from "$lib/server/ledger/errors";
import { listAccounts } from "$lib/server/ledger/accounts";
import {
  buildPain001,
  paymentKind,
  paymentText,
  type Payment,
} from "./pain001";
import type { PaymentFileInput } from "./schemas";

export type ProblemCode =
  | "no_iban"
  | "no_amount"
  | "no_creditor_name"
  | "no_address"
  | "unsupported"
  | "reference";

export interface BillProblem {
  code: ProblemCode;
  message: string;
  /** The bill form field to change. */
  field?: string;
}

export interface PayableBill {
  id: string;
  creditorName: string | null;
  creditorIban: string | null;
  creditorStreet: string | null;
  creditorHouseNumber: string | null;
  creditorPostalCode: string | null;
  creditorTown: string | null;
  creditorCountry: string | null;
  invoiceNumber: string | null;
  documentId: string | null;
  expectedAccountId: string | null;
  amount: Minor | null;
  currency: string;
  remaining: Minor | null;
  dueDate: string | null;
  overdue: boolean;
  problems: BillProblem[];
  /** The newest payment file this bill was in. */
  lastFile: { createdAt: number; executionDate: string } | null;
  /** A payment that may be this bill's is not linked to it yet. */
  maybePaid: boolean;
}

export interface PayingAccount {
  id: string;
  name: string;
  currency: string;
  iban: string;
}

export interface RecentPaymentFile {
  id: string;
  createdAt: number;
  accountName: string;
  count: number;
  /** null: each payment on its bill's due date. */
  executionDate: string | null;
}

const isUnpaid = (b: BillWithStatus) =>
  b.kind === "invoice" &&
  (b.status === "open" || b.status === "partially_paid") &&
  (b.remaining === null || b.remaining > 0);

export function billProblems(bill: BillWithStatus): BillProblem[] {
  const problems: BillProblem[] = [];
  const add = (code: ProblemCode, message: string, field?: string) =>
    problems.push({ code, message, field });
  const name = paymentText(bill.creditorName, 70);
  const iban = bill.creditorIban;
  if (iban === null || !isValidIban(iban)) {
    add("no_iban", "Add the IBAN to pay to.", "creditorIban");
  } else if (paymentKind(iban, bill.currency) === null) {
    add(
      "unsupported",
      "A payment file only works for CHF or EUR to Swiss and Liechtenstein accounts, and for EUR to other SEPA countries.",
      "currency",
    );
  } else {
    const qr = isQrIban(iban);
    const ref = bill.reference ?? "";
    if (qr && !(bill.referenceType === "QRR" && isValidQrr(ref))) {
      add("reference", "A QR-IBAN needs its QR reference.", "reference");
    } else if (!qr && bill.referenceType === "QRR") {
      add("reference", "A QR reference needs a QR-IBAN.", "creditorIban");
    } else if (bill.referenceType === "SCOR" && !isValidScor(ref)) {
      add("reference", "The payment reference is not valid.", "reference");
    }
  }
  if (bill.remaining === null) {
    add("no_amount", "Add the amount.", "amount");
  }
  if (name === "") {
    add("no_creditor_name", "Add who the bill is from.", "creditorName");
  }
  if (
    paymentText(bill.creditorTown, 35) === "" ||
    bill.creditorCountry === null
  ) {
    add(
      "no_address",
      `Add the town and country of ${bill.creditorName ?? "the sender"}.`,
      "creditorTown",
    );
  }
  return problems;
}

async function lastFiles(
  userId: string,
): Promise<Map<string, NonNullable<PayableBill["lastFile"]>>> {
  const rows = await getDB()
    .select({
      billId: paymentFileItems.billId,
      executionDate: paymentFileItems.executionDate,
      createdAt: paymentFiles.createdAt,
    })
    .from(paymentFileItems)
    .innerJoin(
      paymentFiles,
      eq(paymentFiles.id, paymentFileItems.paymentFileId),
    )
    .where(eq(paymentFileItems.userId, userId))
    .orderBy(
      asc(paymentFiles.createdAt),
      asc(paymentFiles.seq),
      asc(paymentFileItems.id),
    );
  return new Map(
    rows.map((r) => [
      r.billId,
      { createdAt: r.createdAt.getTime(), executionDate: r.executionDate },
    ]),
  );
}

export interface PayableBills {
  bills: PayableBill[];
  /** The search for payments already made failed, so `maybePaid` is unknown. */
  paidCheckFailed: boolean;
}

/** Every unpaid invoice, the earliest due first, undated last. */
export async function payableBills(
  userId: string,
  today: string,
): Promise<PayableBills> {
  const views = (await billViews(userId, { today })).filter(isUnpaid);
  const files = await lastFiles(userId);
  const paid = new Set<string>();
  let paidCheckFailed = false;
  try {
    // Unclear ones too: paying twice is worse than a question too many.
    for (const s of (await previewMatching(userId)).suggestions) {
      paid.add(s.billId);
    }
  } catch (err) {
    paidCheckFailed = true;
    console.warn("payment check for payable bills failed", describeError(err));
  }
  const key = (b: PayableBill) => `${b.dueDate ?? "9999-99-99"} ${b.id}`;
  return {
    paidCheckFailed,
    bills: views
      .map((b) => ({
        id: b.id,
        creditorName: b.creditorName,
        creditorIban: b.creditorIban,
        creditorStreet: b.creditorStreet,
        creditorHouseNumber: b.creditorHouseNumber,
        creditorPostalCode: b.creditorPostalCode,
        creditorTown: b.creditorTown,
        creditorCountry: b.creditorCountry,
        invoiceNumber: b.invoiceNumber,
        documentId: b.documentId,
        expectedAccountId: b.expectedAccountId,
        amount: b.amount,
        currency: b.currency,
        remaining: b.remaining,
        dueDate: b.dueDate,
        overdue: b.overdue,
        problems: billProblems(b),
        lastFile: files.get(b.id) ?? null,
        maybePaid: paid.has(b.id),
      }))
      .sort((a, b) => (key(a) < key(b) ? -1 : 1)),
  };
}

const canPayFrom = (iban: string | null): iban is string =>
  iban !== null &&
  /^(CH|LI)/.test(normalizeIban(iban)) &&
  isValidIban(iban) &&
  !isQrIban(iban);

/** The accounts a file can be paid from, and the one to offer first. */
export async function payingAccounts(
  userId: string,
): Promise<{ accounts: PayingAccount[]; defaultAccountId: string | null }> {
  const own = (await listAccounts(userId)).filter(
    (a) => !a.archived && canPayFrom(a.iban),
  );
  const found = own.map((a) => ({
    id: a.id,
    name: a.name,
    currency: a.currency,
    iban: a.iban!,
  }));
  const defaults = new Set(
    (await listAccountSettings(userId))
      .filter((s) => s.defaultPayment)
      .map((s) => s.accountId),
  );
  const chosen = own.filter((a) => defaults.has(a.id));
  const uses = new Map<string, number>();
  for (const b of await billViews(userId, { today: "0000-01-01" })) {
    if (b.expectedAccountId === null) continue;
    uses.set(b.expectedAccountId, (uses.get(b.expectedAccountId) ?? 0) + 1);
  }
  const mostUsed = [...own]
    .filter((a) => uses.has(a.id))
    .sort((a, b) => uses.get(b.id)! - uses.get(a.id)!)[0];
  const pick =
    chosen.find((a) => a.currency === "CHF") ??
    chosen[0] ??
    mostUsed ??
    own.find((a) => a.type === "current") ??
    own.find((a) => isSpendingAccount(a.type)) ??
    own[0];
  return { accounts: found, defaultAccountId: pick?.id ?? null };
}

function addDays(date: string, days: number): string {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

export const MAX_DAYS_AHEAD = 365;

/** The day to ask the bank for: not before today, and not on a weekend. */
export function executionDay(wanted: string, today: string): string {
  const date = wanted < today ? today : wanted;
  const weekday = new Date(`${date}T00:00:00Z`).getUTCDay();
  if (weekday === 6) return addDays(date, 2);
  if (weekday === 0) return addDays(date, 1);
  return date;
}

export const latestExecutionDate = (today: string) =>
  addDays(today, MAX_DAYS_AHEAD);

function localDateTime(now: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return (
    `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}` +
    `T${two(now.getHours())}:${two(now.getMinutes())}:${two(now.getSeconds())}`
  );
}

export interface CreatedPaymentFile {
  id: string;
  fileName: string;
  xml: string;
  count: number;
}

export async function createPaymentFile(
  userId: string,
  input: PaymentFileInput,
  now: Date = new Date(),
): Promise<CreatedPaymentFile> {
  const createdAt = localDateTime(now);
  const today = createdAt.slice(0, 10);
  const latest = latestExecutionDate(today);
  if (input.when === "date") {
    if (input.date! < today) {
      throw new LedgerError("invalid", "Choose today or a later date.", "date");
    }
    if (input.date! > latest) {
      throw new LedgerError(
        "invalid",
        "Choose a date within the next year.",
        "date",
      );
    }
  }
  const messageId = `KEPT-${randomBytes(12).toString("hex")}`;

  return await transaction(async (tx) => {
    const account = await first(
      tx
        .select({
          name: accounts.name,
          iban: accounts.iban,
          archived: accounts.archived,
          bic: institutions.bic,
        })
        .from(accounts)
        .leftJoin(
          institutions,
          and(
            eq(institutions.id, accounts.institutionId),
            eq(institutions.userId, userId),
          ),
        )
        .where(
          and(eq(accounts.userId, userId), eq(accounts.id, input.accountId)),
        )
        .limit(1),
    );
    if (!account) throw notFound("Account");
    if (account.archived || !canPayFrom(account.iban)) {
      throw new LedgerError(
        "invalid",
        "Choose an account with a Swiss or Liechtenstein IBAN that is not a QR-IBAN.",
        "accountId",
      );
    }

    const views = new Map(
      (await billViews(userId, { today })).map((b) => [b.id, b]),
    );
    const filed = await lastFiles(userId);
    const payments = input.billIds.map(
      (
        billId,
        i,
      ): Payment & {
        billId: string;
      } => {
        const bill = views.get(billId);
        if (!bill) throw notFound("Bill");
        const label = billSummary(bill) ?? "A bill";
        if (!isUnpaid(bill)) {
          throw new LedgerError(
            "conflict",
            `${label}: there is nothing left to pay.`,
          );
        }
        if (filed.has(billId) && !input.repeatBillIds.includes(billId)) {
          throw new LedgerError(
            "conflict",
            `${label} is already in a payment file. Check the list before you download again.`,
          );
        }
        const [problem] = billProblems(bill);
        if (problem) {
          throw new LedgerError("invalid", `${label}: ${problem.message}`);
        }
        const wanted =
          input.when === "date" ? input.date! : (bill.dueDate ?? today);
        if (wanted > latest) {
          throw new LedgerError(
            "invalid",
            `${label}: it is due more than a year from now. Choose a date instead.`,
          );
        }
        return {
          billId,
          endToEndId: `E-${randomBytes(16).toString("hex")}`,
          instructionId: `${messageId}-${i + 1}`,
          amount: bill.remaining!,
          currency: bill.currency,
          executionDate: executionDay(wanted, today),
          creditor: {
            name: bill.creditorName!,
            iban: bill.creditorIban!,
            street: bill.creditorStreet,
            houseNumber: bill.creditorHouseNumber,
            postalCode: bill.creditorPostalCode,
            town: bill.creditorTown!,
            country: bill.creditorCountry!,
          },
          reference: bill.reference,
          referenceType: bill.referenceType,
          // The invoice number only stands in where no reference names the bill.
          message:
            bill.referenceType === "QRR" || bill.referenceType === "SCOR"
              ? bill.message
              : paymentText(bill.message, 140) || bill.invoiceNumber,
        };
      },
    );

    const xml = buildPain001({
      messageId,
      createdAt,
      initiatingParty: input.debtorName,
      debtor: { name: input.debtorName, iban: account.iban, bic: account.bic },
      payments,
    });

    const file = (await first(
      tx
        .insert(paymentFiles)
        .values({
          userId,
          accountId: input.accountId,
          messageId,
          executionDate:
            input.when === "date" ? executionDay(input.date!, today) : null,
          debtorName: input.debtorName,
          count: payments.length,
        })
        .returning(),
    ))!;
    const items = await tx
      .insert(paymentFileItems)
      .values(
        payments.map((p) => ({
          userId,
          paymentFileId: file.id,
          billId: p.billId,
          amount: p.amount,
          currency: p.currency,
          executionDate: p.executionDate,
          endToEndId: p.endToEndId,
        })),
      )
      .returning();
    await recordChange({
      userId,
      action: "payment_file.create",
      entityId: file.id,
      summary: account.name,
      after: paymentFileSnapshot(file, items),
    });
    return {
      id: file.id,
      fileName: `kept-payments-${today}.xml`,
      xml,
      count: payments.length,
    };
  }, billsLock(userId));
}

/** For a file that was never uploaded: forgets that its bills were in it. */
export async function discardPaymentFile(
  userId: string,
  id: string,
): Promise<void> {
  await transaction(async (tx) => {
    const file = await first(
      tx
        .select()
        .from(paymentFiles)
        .where(and(eq(paymentFiles.userId, userId), eq(paymentFiles.id, id)))
        .limit(1),
    );
    if (!file) throw notFound("Payment file");
    const items = await tx
      .select()
      .from(paymentFileItems)
      .where(
        and(
          eq(paymentFileItems.userId, userId),
          eq(paymentFileItems.paymentFileId, id),
        ),
      )
      .orderBy(asc(paymentFileItems.id));
    const account = await first(
      tx
        .select({ name: accounts.name })
        .from(accounts)
        .where(
          and(eq(accounts.userId, userId), eq(accounts.id, file.accountId)),
        )
        .limit(1),
    );
    await tx
      .delete(paymentFiles)
      .where(and(eq(paymentFiles.userId, userId), eq(paymentFiles.id, id)));
    await recordChange({
      userId,
      action: "payment_file.delete",
      entityId: id,
      summary: account?.name ?? null,
      before: paymentFileSnapshot(file, items),
    });
  }, billsLock(userId));
}

/** The account holder's name as written into the newest payment file. */
export async function lastDebtorName(userId: string): Promise<string | null> {
  const row = await first(
    getDB()
      .select({ debtorName: paymentFiles.debtorName })
      .from(paymentFiles)
      .where(eq(paymentFiles.userId, userId))
      .orderBy(
        desc(paymentFiles.createdAt),
        desc(paymentFiles.seq),
        asc(paymentFiles.id),
      )
      .limit(1),
  );
  return row?.debtorName ?? null;
}

export async function recentPaymentFiles(
  userId: string,
  limit = 5,
): Promise<RecentPaymentFile[]> {
  const rows = await getDB()
    .select({
      id: paymentFiles.id,
      createdAt: paymentFiles.createdAt,
      accountName: accounts.name,
      count: paymentFiles.count,
      executionDate: paymentFiles.executionDate,
    })
    .from(paymentFiles)
    .innerJoin(accounts, eq(accounts.id, paymentFiles.accountId))
    .where(and(eq(paymentFiles.userId, userId), eq(accounts.userId, userId)))
    .orderBy(
      desc(paymentFiles.createdAt),
      desc(paymentFiles.seq),
      asc(paymentFiles.id),
    )
    .limit(limit);
  return rows.map((r) => ({ ...r, createdAt: r.createdAt.getTime() }));
}
