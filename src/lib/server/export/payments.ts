import { currencyExponent, minor, toDecimalString } from "$lib/money";
import { formatReference } from "$lib/references";
import { listCategories } from "$lib/server/categories";
import { readSnapshot } from "$lib/server/db";
import {
  listAllTransactions,
  listPaymentAccounts,
  parsePaymentsQuery,
  type PaymentFilters,
  type PaymentView,
} from "$lib/server/ledger/payments";
import { getPreferences } from "$lib/server/preferences";
import { csvAmount, toCsv, type CsvCell } from "./csv";

/** Large, because the uncategorized filter reads every match for each page. Below SQLite's limit of bound values. */
const BATCH = 10_000;

/** Ids that are not the user's own are dropped, as the Payments page does. */
async function ownFilters(
  userId: string,
  filters: PaymentFilters,
): Promise<PaymentFilters> {
  const own = { ...filters };
  if (own.accountIds) {
    const known = new Set((await listPaymentAccounts(userId)).map((a) => a.id));
    own.accountIds = own.accountIds.filter((id) => known.has(id));
    if (own.accountIds.length === 0) delete own.accountIds;
  }
  if (
    own.categoryId &&
    !(await listCategories(userId)).some((c) => c.id === own.categoryId)
  ) {
    delete own.categoryId;
  }
  return own;
}

function row(payment: PaymentView): CsvCell[] {
  const { reference, originalAmount, originalCurrency } = payment;
  return [
    payment.bookingDate,
    payment.accountName,
    payment.counterpartyName,
    payment.counterpartyIban,
    payment.description,
    // Ungrouped, a spreadsheet reads the 27 digits as a number and rounds them.
    reference !== null && payment.referenceType === "QRR"
      ? formatReference(reference)
      : reference,
    payment.categoryName,
    payment.splits.length === 0
      ? null
      : payment.splits
          .map(
            (s) =>
              `${s.categoryName ?? "Uncategorized"} ${toDecimalString(
                minor(Math.abs(s.amount)),
                currencyExponent(payment.currency),
              )}`,
          )
          .join("; "),
    csvAmount(payment.amount, payment.currency),
    payment.currency,
    originalAmount !== null && originalCurrency !== null
      ? csvAmount(originalAmount, originalCurrency)
      : null,
    originalCurrency,
  ];
}

/** Every payment the Payments page's filters in `params` match, on all pages. */
export async function paymentsCsv(
  userId: string,
  params: URLSearchParams,
): Promise<string> {
  const query = parsePaymentsQuery(params);
  const filters = await ownFilters(userId, query.filters);
  const payments = await readSnapshot(async () => {
    const all: PaymentView[] = [];
    for (let page = 1; ; page++) {
      const result = await listAllTransactions(userId, {
        filters,
        sort: query.sort,
        order: query.order,
        page,
        pageSize: BATCH,
      });
      all.push(...result.items);
      if (page >= result.pageCount) return all;
    }
  });
  return toCsv(
    [
      "Date",
      "Account",
      "Payee",
      "IBAN",
      "Description",
      "Reference",
      "Category",
      "Parts",
      "Amount",
      "Currency",
      "Original amount",
      "Original currency",
    ],
    payments.map(row),
    (await getPreferences(userId)).locale,
  );
}
