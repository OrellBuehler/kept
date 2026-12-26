import { fail, redirect } from "@sveltejs/kit";
import { slipCount } from "$lib/bill-slips";
import { isSpendingAccount } from "$lib/ledger-types";
import { requireUser } from "$lib/server/auth/guards";
import {
  allocateFromInput,
  listBillAllocations,
} from "$lib/server/bills/allocations";
import {
  attachDocument,
  deleteDocumentIfUnused,
  sweepUnreferencedDocuments,
  cancelBill,
  deleteBill,
  uncancelBill,
  updateBill,
  type BillView,
} from "$lib/server/bills/bills";
import { autoMatchQuietly } from "$lib/server/bills/auto-match";
import { candidateTransactions } from "$lib/server/bills/candidates";
import { todayLocal } from "$lib/server/bills/dates";
import { pdfErrorMessage } from "$lib/server/bills/draft";
import { getDocumentMeta, storeDocument } from "$lib/server/bills/documents";
import { draftForDocument } from "$lib/server/bills/extraction";
import { readUpload, uploadFailure } from "$lib/server/bills/http";
import {
  BILL_FORM_FIELDS,
  allocateFormSchema,
  billInputSchema,
  dismissForBillFormSchema,
  removeAllocationFormSchema,
  withoutAbsentAddress,
} from "$lib/server/bills/schemas";
import { billsOfDocument } from "$lib/server/bills/slips";
import { billView } from "$lib/server/bills/status";
import {
  dismissSuggestion,
  getSuggestions,
  listDismissed,
  removeAllocation,
  undismissSuggestion,
} from "$lib/server/bills/suggestions";
import { linksByEntity } from "$lib/server/external-api/links";
import { parseForm, safeValues } from "$lib/server/forms";
import { listAccounts } from "$lib/server/ledger/accounts";
import { ledgerFailure, orNotFoundAsync } from "$lib/server/ledger/http";
import type { Actions, PageServerLoad } from "./$types";

function positiveInt(value: string | null): number {
  return value !== null && /^\d{1,6}$/.test(value)
    ? Math.max(1, Number(value))
    : 1;
}

/** How many payment slips of the bill's PDF no bill was made from yet. */
async function slipsWithoutBill(userId: string, bill: BillView) {
  const slips = slipCount(bill.extraction?.warnings ?? []);
  if (!bill.documentId || slips < 2) return 0;
  const made = await billsOfDocument(userId, bill.documentId);
  // Two bills for the same payment were made from one slip.
  const billed = new Set(
    made.map((b) =>
      JSON.stringify([
        b.creditorIban,
        b.reference,
        b.amount,
        b.currency,
        b.message,
      ]),
    ),
  );
  return Math.max(0, slips - billed.size);
}

export const load: PageServerLoad = async ({ locals, params, url }) => {
  const user = requireUser(locals);
  const bill = await orNotFoundAsync(() =>
    billView(user.id, params.id, { today: todayLocal() }),
  );
  const q = url.searchParams.get("q")?.trim() ?? "";
  const links =
    (await linksByEntity(user.id, "bill", [bill.id]))[bill.id] ?? [];
  return {
    bill,
    links: links.map(({ id, label, url, source }) => ({
      id,
      label,
      url,
      source,
    })),
    allocations: await listBillAllocations(user.id, bill.id),
    suggestions: await getSuggestions(user.id, { billId: bill.id }),
    dismissed: await listDismissed(user.id, bill.id),
    candidates: await candidateTransactions(user.id, bill.id, {
      q,
      page: positiveInt(url.searchParams.get("page")),
    }),
    candidateQuery: q,
    accounts: (await listAccounts(user.id))
      .filter(
        (a) =>
          a.id === bill.expectedAccountId ||
          (!a.archived && isSpendingAccount(a.type)),
      )
      .map((a) => ({ id: a.id, name: a.name, currency: a.currency })),
    document: bill.documentId
      ? await orNotFoundAsync(() => getDocumentMeta(user.id, bill.documentId!))
      : null,
    slipsWithoutBill: await slipsWithoutBill(user.id, bill),
  };
};

export const actions: Actions = {
  update: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const form = await request.formData();
    const values = safeValues(form, BILL_FORM_FIELDS);
    const parsed = parseForm(billInputSchema, form);
    if (!parsed.ok) {
      return fail(400, { action: "update", errors: parsed.errors, values });
    }
    try {
      await updateBill(
        user.id,
        params.id,
        withoutAbsentAddress(parsed.data, form),
      );
      await autoMatchQuietly(user.id);
      return { success: true as const, action: "update" as const };
    } catch (err) {
      return ledgerFailure("update", err, values);
    }
  },

  cancel: async ({ locals, params }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() => cancelBill(user.id, params.id));
    return { success: true as const, action: "cancel" as const };
  },

  uncancel: async ({ locals, params }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() => uncancelBill(user.id, params.id));
    return { success: true as const, action: "uncancel" as const };
  },

  delete: async ({ locals, params }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() => deleteBill(user.id, params.id));
    redirect(303, "/bills");
  },

  allocate: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const form = await request.formData();
    const values = safeValues(form, ["transactionId", "amount"]);
    const parsed = parseForm(allocateFormSchema, form);
    if (!parsed.ok) {
      return fail(400, { action: "allocate", errors: parsed.errors, values });
    }
    try {
      await allocateFromInput(
        user.id,
        params.id,
        parsed.data.transactionId,
        parsed.data.amount,
        "user",
      );
      return { success: true as const, action: "allocate" as const };
    } catch (err) {
      return ledgerFailure("allocate", err, values);
    }
  },

  removeAllocation: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const form = await request.formData();
    const values = safeValues(form, ["allocationId"]);
    const parsed = parseForm(removeAllocationFormSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "removeAllocation",
        errors: parsed.errors,
        values,
      });
    }
    const owned = (await listBillAllocations(user.id, params.id)).some(
      (a) => a.id === parsed.data.allocationId,
    );
    if (!owned) {
      return fail(404, {
        action: "removeAllocation",
        errors: { form: ["Linked payment not found."] },
        values,
      });
    }
    try {
      await removeAllocation(user.id, parsed.data.allocationId);
      return { success: true as const, action: "removeAllocation" as const };
    } catch (err) {
      return ledgerFailure("removeAllocation", err, values);
    }
  },

  dismissSuggestion: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const form = await request.formData();
    const values = safeValues(form, ["transactionId"]);
    const parsed = parseForm(dismissForBillFormSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "dismissSuggestion",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await dismissSuggestion(user.id, params.id, parsed.data.transactionId);
      return { success: true as const, action: "dismissSuggestion" as const };
    } catch (err) {
      return ledgerFailure("dismissSuggestion", err, values);
    }
  },

  undismiss: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const form = await request.formData();
    const values = safeValues(form, ["transactionId"]);
    const parsed = parseForm(dismissForBillFormSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "undismiss",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await undismissSuggestion(user.id, params.id, parsed.data.transactionId);
      return { success: true as const, action: "undismiss" as const };
    } catch (err) {
      return ledgerFailure("undismiss", err, values);
    }
  },

  attachDocument: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    const upload = await readUpload(await request.formData());
    if (!upload.ok) return uploadFailure("attachDocument", upload.message);
    await sweepUnreferencedDocuments(user.id);
    let storedId: string | null = null;
    try {
      storedId = (
        await storeDocument(
          user.id,
          upload.bytes,
          upload.fileName,
          upload.mimeType,
        )
      ).id;
      await attachDocument(user.id, params.id, storedId);
      return { success: true as const, action: "attachDocument" as const };
    } catch (err) {
      await deleteDocumentIfUnused(user.id, storedId);
      return ledgerFailure("attachDocument", err);
    }
  },

  reextract: async ({ locals, params }) => {
    const user = requireUser(locals);
    const bill = await orNotFoundAsync(() =>
      billView(user.id, params.id, { today: todayLocal() }),
    );
    if (!bill.documentId) {
      return fail(400, {
        action: "reextract",
        errors: { form: ["This bill has no document."] },
        values: {},
      });
    }
    const { draft, extraction } = await draftForDocument(
      user.id,
      bill.documentId,
      { refresh: true, like: bill },
    );
    if (!draft) {
      return fail(400, {
        action: "reextract",
        errors: {
          form: extraction.warnings.length
            ? extraction.warnings
            : [pdfErrorMessage("unreadable")],
        },
        values: {},
      });
    }
    return {
      success: true as const,
      action: "reextract" as const,
      draft,
      extraction,
    };
  },
};
