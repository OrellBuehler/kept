import { fail } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import { allocateFromInput } from "$lib/server/bills/allocations";
import { todayLocal } from "$lib/server/bills/dates";
import {
  confirmFormSchema,
  dismissFormSchema,
} from "$lib/server/bills/schemas";
import {
  filterBills,
  paginateBills,
  parseBillListQuery,
} from "$lib/server/bills/list";
import { billViews, countBills, groupBills } from "$lib/server/bills/status";
import {
  dismissSuggestion,
  previewMatching,
  runAutoMatching,
  type SuggestionView,
} from "$lib/server/bills/suggestions";
import { parseForm, safeValues } from "$lib/server/forms";
import { ledgerFailure } from "$lib/server/ledger/http";
import type { Actions, PageServerLoad } from "./$types";
import { describeError } from "$lib/server/errors";

export const load: PageServerLoad = async ({ locals, url }) => {
  const user = requireUser(locals);
  const today = todayLocal();
  let autoMatchPending = 0;
  let suggestions: SuggestionView[] = [];
  let suggestionsTruncated = false;
  let matchingFailed = false;
  try {
    // Viewing the page never writes; matches are confirmed by "Match now" or on save paths.
    const result = await previewMatching(user.id);
    autoMatchPending = result.autoPending;
    suggestions = result.suggestions;
    suggestionsTruncated = result.truncated;
  } catch (err) {
    // The overview must still render; the flag tells the UI matching did not run.
    console.warn("matching preview failed", describeError(err));
    matchingFailed = true;
  }
  const views = await billViews(user.id, { today });
  const all = groupBills(views, { today });
  const query = parseBillListQuery(url.searchParams);
  return {
    today,
    groups: {
      overdue: all.overdue,
      dueSoon: all.dueSoon,
      awaitingRefund: all.awaitingRefund,
    },
    openLater: all.openOther,
    suggestions,
    suggestionsTruncated,
    matchingFailed,
    counts: countBills(views, all),
    autoMatchPending,
    query,
    list: paginateBills(filterBills(views, query), query.page),
  };
};

const confirmFields = ["billId", "transactionId", "amount"] as const;

export const actions: Actions = {
  matchNow: async ({ locals }) => {
    const user = requireUser(locals);
    try {
      const result = await runAutoMatching(user.id);
      return {
        success: true as const,
        action: "matchNow" as const,
        matched: result.matched,
      };
    } catch (err) {
      return ledgerFailure("matchNow", err);
    }
  },

  confirmSuggestion: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, confirmFields);
    const parsed = parseForm(confirmFormSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "confirmSuggestion",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await allocateFromInput(
        user.id,
        parsed.data.billId,
        parsed.data.transactionId,
        parsed.data.amount,
        "user",
      );
      return { success: true as const, action: "confirmSuggestion" as const };
    } catch (err) {
      return ledgerFailure("confirmSuggestion", err, values);
    }
  },

  dismissSuggestion: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, ["billId", "transactionId"]);
    const parsed = parseForm(dismissFormSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "dismissSuggestion",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await dismissSuggestion(
        user.id,
        parsed.data.billId,
        parsed.data.transactionId,
      );
      return { success: true as const, action: "dismissSuggestion" as const };
    } catch (err) {
      return ledgerFailure("dismissSuggestion", err, values);
    }
  },
};
