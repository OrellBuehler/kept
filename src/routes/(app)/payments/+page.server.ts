import { fail } from "@sveltejs/kit";
import { z } from "zod";
import { requireUser } from "$lib/server/auth/guards";
import {
  assignCategories,
  assignCategoriesSchema,
  listCategories,
} from "$lib/server/categories";
import { upcomingPayments } from "$lib/server/forecast/upcoming";
import { localToday } from "$lib/server/ledger/balances";
import { ledgerFailure } from "$lib/server/ledger/http";
import {
  listAllTransactions,
  listPaymentAccounts,
  paymentTotals,
  parsePaymentsQuery,
} from "$lib/server/ledger/payments";
import { getPreferences } from "$lib/server/preferences";
import { receiptCounts } from "$lib/server/receipts/receipts";
import {
  DEFAULT_PAYMENT_SORT,
  DEFAULT_SORT_ORDER,
  PAYMENT_DIRECTIONS,
  PAYMENT_SORTS,
  SORT_ORDERS,
} from "$lib/payments-types";
import type { Actions, PageServerLoad } from "./$types";

/**
 * Every transaction of every account in one list, plus what is still expected.
 * All state of the list is in the URL (`parsePaymentsQuery` lists the params);
 * the one action files the selected payments.
 */
export const load: PageServerLoad = async ({ locals, url }) => {
  const user = requireUser(locals);
  const today = localToday();
  const query = parsePaymentsQuery(
    url.searchParams,
    (await getPreferences(user.id)).pageSize,
  );
  const accounts = await listPaymentAccounts(user.id);
  const categories = await listCategories(user.id);

  // Ids that are not the user's own are dropped, not searched for.
  const filters = { ...query.filters };
  const raw = { ...query.raw };
  const filterErrors = { ...query.errors };
  if (filters.accountIds) {
    const known = new Set(accounts.map((a) => a.id));
    const own = filters.accountIds.filter((id) => known.has(id));
    if (own.length !== filters.accountIds.length) {
      filterErrors.account = ["Choose an account from the list."];
    }
    raw.account = own;
    if (own.length > 0) filters.accountIds = own;
    else delete filters.accountIds;
  }
  if (
    filters.categoryId &&
    !categories.some((c) => c.id === filters.categoryId)
  ) {
    filterErrors.category = ["Choose a category from the list."];
    raw.category = "";
    raw.direct = false;
    delete filters.categoryId;
    delete filters.direct;
  }

  const page = await listAllTransactions(user.id, {
    filters,
    sort: query.sort,
    order: query.order,
    page: query.page,
    pageSize: query.pageSize,
  });
  const receipts = await receiptCounts(
    user.id,
    page.items.map((t) => t.id),
  );

  return {
    today,
    transactions: {
      ...page,
      items: page.items.map((t) => ({ ...t, receipts: receipts[t.id] ?? 0 })),
    },
    /** Money in and out of everything the filters match, per currency. */
    totals: await paymentTotals(user.id, filters),
    /** Not yet booked, from today on: only the account filter and `days` narrow it. */
    upcoming: await upcomingPayments(user.id, {
      today,
      days: query.days,
      accountIds: filters.accountIds,
    }),
    upcomingDays: query.days,
    accounts,
    categories,
    filters: raw,
    filterErrors,
    sort: { key: query.sort, order: query.order },
    options: {
      sorts: PAYMENT_SORTS,
      orders: SORT_ORDERS,
      directions: PAYMENT_DIRECTIONS,
      defaultSort: { key: DEFAULT_PAYMENT_SORT, order: DEFAULT_SORT_ORDER },
    },
  };
};

export const actions = {
  /** Sets or clears the category of the selected payments (`transactionId` repeats). */
  categorize: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const parsed = assignCategoriesSchema.safeParse({
      transactionId: form.getAll("transactionId"),
      categoryId: form.get("categoryId") ?? undefined,
      onlyUncategorized: form.get("onlyUncategorized") ?? undefined,
    });
    if (!parsed.success) {
      return fail(400, {
        action: "categorize",
        errors: z.flattenError(parsed.error).fieldErrors,
      });
    }
    try {
      return {
        success: true as const,
        action: "categorize" as const,
        categorized: await assignCategories(
          user.id,
          parsed.data.transactionId,
          parsed.data.categoryId,
          { onlyUncategorized: parsed.data.onlyUncategorized !== null },
        ),
      };
    } catch (err) {
      return ledgerFailure("categorize", err, {});
    }
  },
} satisfies Actions;
