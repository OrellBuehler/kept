import { currencyExponent, minor, parseAmount, type Minor } from "$lib/money";

export interface SplitRow {
  categoryId: string;
  amount: string;
  note: string;
}

export interface RowErrors {
  category?: string;
  amount?: string;
}

export interface SplitCheck {
  /** What stays under the payment's own category, without sign; 0 or less when the parts use it up. */
  rest: Minor;
  /** Same order as the rows; a blank row has none. */
  rows: RowErrors[];
  /** Rows the server would keep. */
  filled: number;
}

export function isBlankRow(row: SplitRow): boolean {
  return (
    row.categoryId === "" && row.amount.trim() === "" && row.note.trim() === ""
  );
}

function readAmount(text: string, currency: string): Minor | string {
  try {
    const value = parseAmount(text, currencyExponent(currency));
    return value > 0 ? value : "Enter an amount above zero.";
  } catch (err) {
    if (err instanceof SyntaxError) return "Enter a valid amount, e.g. 12.50.";
    if (err instanceof RangeError) {
      return "Amount has too many decimal places or is too large.";
    }
    throw err;
  }
}

/** The server checks the same again; this is only so that a message sits at its row. */
export function checkSplit(
  payment: { amount: number; categoryId: string | null },
  rows: readonly SplitRow[],
  currency: string,
): SplitCheck {
  let rest = Math.abs(payment.amount);
  let filled = 0;
  const used = new Set([payment.categoryId ?? ""]);
  const errors = rows.map((row): RowErrors => {
    if (isBlankRow(row)) return {};
    filled++;
    const out: RowErrors = {};
    if (row.categoryId === "") out.category = "Choose a category.";
    else if (used.has(row.categoryId)) {
      out.category = "Choose another category.";
    }
    used.add(row.categoryId);
    const amount = readAmount(row.amount, currency);
    if (typeof amount === "string") out.amount = amount;
    else rest -= amount;
    return out;
  });
  return { rest: minor(rest), rows: errors, filled };
}

/** Categories a row can still take; its own choice stays listed. */
export function categoriesForRow<T extends { id: string }>(
  categories: readonly T[],
  mainCategoryId: string | null,
  rows: readonly SplitRow[],
  index: number,
): T[] {
  const taken = new Set(rows.map((r) => r.categoryId));
  if (mainCategoryId) taken.add(mainCategoryId);
  return categories.filter(
    (c) => c.id === rows[index]?.categoryId || !taken.has(c.id),
  );
}
