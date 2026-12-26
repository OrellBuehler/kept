import { and, eq, lte } from "drizzle-orm";
import { ACCOUNT_TYPE_LABELS } from "$lib/account-types";
import { shareToInput } from "$lib/money";
import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
import type { AppLocale } from "$lib/preferences";
import { DEDUCTION_LABELS } from "$lib/tax-deductions";
import { readDocument } from "$lib/server/bills/documents";
import { listCategories } from "$lib/server/categories";
import { addDays } from "$lib/server/dashboard/dates";
import {
  accounts,
  balanceSnapshots,
  getDB,
  transactions,
} from "$lib/server/db";
import { describeError } from "$lib/server/errors";
import { listAccountNames, listAccounts } from "$lib/server/ledger/accounts";
import { localToday } from "$lib/server/ledger/balances";
import { LedgerError } from "$lib/server/ledger/errors";
import { listContributions } from "$lib/server/pillar3a/contributions";
import { getPreferences } from "$lib/server/preferences";
import { buildReport, type ReportKind } from "$lib/server/reports";
import {
  deductionSummary,
  type DeductionSummary,
} from "$lib/server/tax/deductions";
import { paymentLines } from "$lib/server/tax/tax";
import { csvAmount, toCsv } from "./csv";
import {
  yearDocuments,
  yearReceipts,
  type YearDocument,
} from "./year-end-documents";
import { zipStream, type ZipEntry } from "./zip";

/** Documents beyond this stay out: the archive format ends at 4 GB. */
export const MAX_FOLDER_DOCUMENT_BYTES = 1024 ** 3;

/**
 * The balance of every account at the end of `date`. An archived account counts
 * until the day it was archived, as in net worth.
 */
async function balancesCsv(
  userId: string,
  date: string,
  locale: AppLocale,
): Promise<string> {
  const db = getDB();
  const archivedAt = new Map(
    (
      await db
        .select({ id: accounts.id, archivedAt: accounts.archivedAt })
        .from(accounts)
        .where(eq(accounts.userId, userId))
    ).map((a) => [a.id, a.archivedAt]),
  );
  const withSnapshot = new Set(
    (
      await db
        .selectDistinct({ accountId: balanceSnapshots.accountId })
        .from(balanceSnapshots)
        .where(
          and(
            eq(balanceSnapshots.userId, userId),
            lte(balanceSnapshots.date, date),
          ),
        )
    ).map((s) => s.accountId),
  );
  const withPayment = new Set(
    (
      await db
        .selectDistinct({ accountId: transactions.accountId })
        .from(transactions)
        .where(
          and(
            eq(transactions.userId, userId),
            lte(transactions.bookingDate, date),
          ),
        )
    ).map((t) => t.accountId),
  );
  const listed = (await listAccounts(userId, date)).filter((a) => {
    const at = archivedAt.get(a.id);
    return !a.archived || (!!at && localToday(at) > date);
  });
  return toCsv(
    [
      "Date",
      "Account",
      "Bank or provider",
      "Type",
      "IBAN",
      "Balance",
      "Currency",
      "Your share (%)",
      "Your share of the balance",
      "Note",
    ],
    listed.map((a) => {
      // Without anything recorded by then, 0.00 would be a claim Kept cannot make.
      // The opening balance also holds on the evening before its date.
      const unknown =
        !withSnapshot.has(a.id) &&
        a.holdings === null &&
        a.balance === a.cashBalance &&
        (a.openingDate === null
          ? a.openingBalance === 0 && !withPayment.has(a.id)
          : a.openingDate > addDays(date, 1));
      return [
        date,
        a.name,
        a.institution?.name ?? null,
        ACCOUNT_TYPE_LABELS[a.type],
        a.iban,
        unknown ? null : csvAmount(a.balance, a.currency),
        a.currency,
        { number: shareToInput(a.shareBps) },
        unknown ? null : csvAmount(a.shareBalance, a.currency),
        unknown
          ? "No balance recorded for this date"
          : a.holdings?.estimated
            ? "Estimated: an exchange rate is missing"
            : null,
      ];
    }),
    locale,
  );
}

async function deductionsCsv(
  userId: string,
  summary: DeductionSummary,
  accountNames: ReadonlyMap<string, string>,
  locale: AppLocale,
): Promise<string> {
  const categoryNames = new Map(
    (await listCategories(userId)).map((c) => [c.id, c.name]),
  );
  const lines = [
    ...summary.totals.flatMap((t) =>
      t.lines.map((line) => ({ type: t.type, line })),
    ),
    ...summary.excluded.map((line) => ({ type: line.type, line })),
  ].sort((a, b) => a.line.date.localeCompare(b.line.date));
  return toCsv(
    [
      "Date",
      "Deduction",
      "Payee",
      "Account",
      "Category",
      "Amount",
      "Currency",
      "Counted",
    ],
    lines.map(({ type, line }) => [
      line.date,
      DEDUCTION_LABELS[type],
      line.label,
      accountNames.get(line.accountId) ?? null,
      line.categoryId ? (categoryNames.get(line.categoryId) ?? null) : null,
      csvAmount(line.amount, line.currency),
      line.currency,
      line.excluded ? "no" : "yes",
    ]),
    locale,
  );
}

async function pillar3aCsv(
  userId: string,
  summary: DeductionSummary,
  accountNames: ReadonlyMap<string, string>,
  locale: AppLocale,
): Promise<string> {
  const contributions = await listContributions(userId, { year: summary.year });
  const leftOut = new Set(summary.excluded.map((line) => line.key));
  return toCsv(
    [
      "Date",
      "Portfolio",
      "Account",
      "Paid from",
      "Kind",
      "Buy-in for",
      "Amount",
      "Currency",
      "Note",
      "Counted",
    ],
    contributions
      .toReversed()
      .map((c) => [
        c.date,
        c.portfolioName,
        accountNames.get(c.accountId) ?? null,
        c.paidFromAccountId
          ? (accountNames.get(c.paidFromAccountId) ?? null)
          : null,
        c.kind === "buy_in" ? "Buy-in" : "Ordinary",
        c.gapYears.join(", "),
        csvAmount(c.amount, PILLAR_3A_CURRENCY),
        PILLAR_3A_CURRENCY,
        c.note,
        leftOut.has(c.key) ? "no" : "yes",
      ]),
    locale,
  );
}

/** A report as the Taxes page offers it; null when the year has nothing for it. */
async function report(
  userId: string,
  kind: ReportKind,
  year: number,
  today: string,
): Promise<Uint8Array | null> {
  try {
    return (await buildReport(userId, kind, { year: String(year) }, today))
      .bytes;
  } catch (err) {
    if (err instanceof LedgerError && err.code === "not_found") return null;
    throw err;
  }
}

const section = (title: string, lines: readonly string[]) =>
  lines.length === 0 ? [] : ["", title, ...lines.map((line) => `- ${line}`)];

export interface YearEndFolder {
  fileName: string;
  body: ReadableStream<Uint8Array>;
}

/**
 * Everything of one tax year in a ZIP. Reports and tables are built up front;
 * the documents are read one by one while the download runs, and README.txt
 * comes last so that it can name the ones that could not be read.
 */
export async function yearEndFolder(
  userId: string,
  year: number,
  options: { today?: string; maxDocumentBytes?: number } = {},
): Promise<YearEndFolder> {
  const today = options.today ?? localToday();
  const maxBytes = options.maxDocumentBytes ?? MAX_FOLDER_DOCUMENT_BYTES;
  const end = `${year}-12-31`;
  const balanceDate = today < end ? today : end;
  const { locale } = await getPreferences(userId);
  const summary = await deductionSummary(userId, year);
  const accountNames = new Map(
    (await listAccountNames(userId)).map((a) => [a.id, a.name]),
  );

  const files: ZipEntry[] = [];
  const contents: string[] = [];
  const notes: string[] = [];
  const add = (name: string, about: string, data: Uint8Array | string) => {
    files.push({
      name,
      bytes: typeof data === "string" ? new TextEncoder().encode(data) : data,
    });
    contents.push(`${name}: ${about}`);
  };

  const taxPayments = await report(userId, "tax", year, today);
  if (taxPayments) {
    add(
      `tax-payments-${year}.pdf`,
      "tax payments and what the tax office counted",
      taxPayments,
    );
  } else {
    notes.push(
      `There is no tax payments report: nothing is recorded for ${year}.`,
    );
  }
  add(
    `deductions-${year}.pdf`,
    "deductions by type",
    (await report(userId, "tax-deductions", year, today))!,
  );
  add(
    `deductions-${year}.csv`,
    "the deductions, one row per payment or part of a split payment",
    await deductionsCsv(userId, summary, accountNames, locale),
  );
  add(
    `balances-${balanceDate}.csv`,
    `the balance of each account on ${balanceDate}`,
    await balancesCsv(userId, balanceDate, locale),
  );
  add(
    `pillar-3a-${year}.csv`,
    "contributions to pillar 3a",
    await pillar3aCsv(userId, summary, accountNames, locale),
  );
  if (today <= end) {
    notes.push(`${year} is not over: balances are as of ${balanceDate}.`);
  }

  const deductible = new Set(
    summary.totals.flatMap((t) =>
      t.lines.flatMap((line) => line.transactionId ?? []),
    ),
  );
  const found = await yearDocuments(userId, year, deductible);
  const receipts = await yearReceipts(
    userId,
    [
      ...new Set([
        ...deductible,
        ...(await paymentLines(userId, year)).map((line) => line.id),
      ]),
    ],
    new Set(found.documents.map((d) => d.documentId)),
  );
  const included: YearDocument[] = [];
  const tooMuch: string[] = [];
  let size = 0;
  for (const document of [...found.documents, ...receipts]) {
    if (size + document.size > maxBytes) {
      tooMuch.push(document.path);
      continue;
    }
    size += document.size;
    included.push(document);
  }

  async function* entries(): AsyncGenerator<ZipEntry> {
    yield* files;
    const unreadable: string[] = [];
    for (const document of included) {
      let bytes: Uint8Array;
      try {
        ({ bytes } = await readDocument(userId, document.documentId));
      } catch (err) {
        console.error(
          "year-end folder: a document could not be read: %s",
          describeError(err),
        );
        unreadable.push(document.path);
        continue;
      }
      yield { name: document.path, bytes, stored: true };
    }
    const read = (folder: string) =>
      included.filter(
        (d) => d.path.startsWith(folder) && !unreadable.includes(d.path),
      ).length;
    const receiptCount = read("receipts/");
    const readme = [
      `Year-end folder ${year}`,
      `Made by Kept on ${today}.`,
      ...section("In this folder", [
        ...contents,
        `documents: ${read("documents/")} from bills for tax payments or deductions`,
        ...(receiptCount > 0
          ? [`receipts: ${receiptCount} attached to those payments`]
          : []),
      ]),
      ...section("Notes", notes),
      ...section("Missing: these documents could not be read", unreadable),
      ...section(
        `Missing: the folder holds at most ${Math.round(maxBytes / 1024 ** 2)} MB of documents`,
        tooMuch,
      ),
      ...section("Bills without a document in Kept", found.withoutDocument),
    ];
    yield {
      name: "README.txt",
      bytes: new TextEncoder().encode(`${readme.join("\r\n")}\r\n`),
    };
  }

  return {
    fileName: `kept-year-end-${year}-${today}.zip`,
    body: zipStream(entries()),
  };
}
