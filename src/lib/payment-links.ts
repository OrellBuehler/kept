import type { SankeyNode } from "$lib/sankey";
import type { CategoryChange } from "$lib/server/review";

type Period = { from: string; to: string };

/**
 * Query strings for the Payments list, for the rows that link into it. The list
 * has to show what the row's figure counted: one currency, and no transfers
 * between own accounts.
 */
export function paymentsQuery(
  query: Period & {
    /** Null for the payments without a category. */
    categoryId: string | null;
    /** Null where the figure spans currencies. */
    currency: string | null;
    direction?: "in" | "out";
    /** Only the category itself, for a figure without its subcategories. */
    direct?: boolean;
  },
): string {
  const params = new URLSearchParams(
    query.categoryId === null
      ? // This list leaves transfers out already.
        { uncategorized: "true" }
      : { category: query.categoryId, transfers: "false" },
  );
  if (query.direct) params.set("direct", "true");
  if (query.currency !== null) params.set("currency", query.currency);
  if (query.direction) params.set("direction", query.direction);
  params.set("from", query.from);
  params.set("to", query.to);
  return `?${params}`;
}

/** Behind a node of the year review's diagram; null for the sums, which have no list. */
export function nodeQuery(
  node: SankeyNode,
  currency: string,
  { from, to }: Period,
): string | null {
  const uncategorized = node.kind === "uncategorized";
  if (!uncategorized && node.kind !== "income" && node.kind !== "expense") {
    return null;
  }
  return paymentsQuery({
    categoryId: uncategorized ? null : node.id.slice(node.kind.length + 1),
    currency,
    direction: uncategorized ? (node.column === 0 ? "in" : "out") : undefined,
    from,
    to,
  });
}

/** Behind a "vs last year" row: this year's payments; null when there are none. */
export function changeQuery(
  change: CategoryChange,
  currency: string,
  { from, to }: Period,
): string | null {
  if (change.amount === 0) return null;
  return paymentsQuery({
    categoryId: change.categoryId,
    currency,
    direction:
      change.categoryId !== null
        ? undefined
        : change.side === "income"
          ? "in"
          : "out",
    from,
    to,
  });
}

/** First and last day of a "YYYY-MM" month. */
export function monthRange(month: string): Period {
  const [year, number] = month.split("-").map(Number) as [number, number];
  const lastDay = new Date(Date.UTC(year, number, 0)).getUTCDate();
  return { from: `${month}-01`, to: `${month}-${lastDay}` };
}

/** From January to the last day of a "YYYY-MM" month: what a yearly budget counts. */
export function yearToMonthRange(month: string): Period {
  return { from: `${month.slice(0, 4)}-01-01`, to: monthRange(month).to };
}
