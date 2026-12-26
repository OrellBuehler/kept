import { requireUser } from "$lib/server/auth/guards";
import { todayLocal } from "$lib/server/bills/dates";
import { parseForm } from "$lib/server/forms";
import { LedgerError } from "$lib/server/ledger/errors";
import { ledgerFailure } from "$lib/server/ledger/http";
import { setCreditorAddress } from "$lib/server/bills/bills";
import { fillAddressesFromDocuments } from "$lib/server/payment-files/addresses";
import {
  discardPaymentFile,
  lastDebtorName,
  payableBills,
  payingAccounts,
  recentPaymentFiles,
} from "$lib/server/payment-files/payment-files";
import {
  discardFileSchema,
  fillAddressesSchema,
  saveAddressSchema,
} from "$lib/server/payment-files/schemas";
import { fail } from "@sveltejs/kit";
import type { Actions, PageServerLoad } from "./$types";

export const load: PageServerLoad = async ({ locals, url }) => {
  const user = requireUser(locals);
  const today = todayLocal();
  const { bills, paidCheckFailed } = await payableBills(user.id, today);
  const { accounts, defaultAccountId } = await payingAccounts(user.id);
  const asked = new Set(url.searchParams.getAll("bill"));
  return {
    today,
    bills,
    paidCheckFailed,
    preselected: bills.filter((b) => asked.has(b.id)).map((b) => b.id),
    accounts,
    defaultAccountId,
    debtorName:
      (await lastDebtorName(user.id)) ??
      (user.displayName || user.username).slice(0, 70),
    recentFiles: await recentPaymentFiles(user.id),
  };
};

export const actions: Actions = {
  fillAddresses: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const parsed = fillAddressesSchema.safeParse({
      billIds: form.getAll("billIds"),
    });
    if (!parsed.success) {
      return fail(400, {
        action: "fillAddresses",
        errors: { form: parsed.error.issues.map((i) => i.message) },
        values: {},
      });
    }
    const result = await fillAddressesFromDocuments(
      user.id,
      parsed.data.billIds,
    );
    return {
      success: true as const,
      action: "fillAddresses" as const,
      ...result,
    };
  },

  saveAddress: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const parsed = parseForm(saveAddressSchema, form);
    if (!parsed.ok) {
      return fail(400, {
        action: "saveAddress",
        errors: parsed.errors,
        values: {},
      });
    }
    const { billId, creditorIban, ...address } = parsed.data;
    try {
      const saved = await setCreditorAddress(
        user.id,
        billId,
        address,
        (now) => (now.creditorIban ?? "") !== creditorIban,
      );
      if (!saved) {
        throw new LedgerError(
          "conflict",
          "The IBAN of this bill has changed. Reload the page and try again.",
        );
      }
    } catch (err) {
      return ledgerFailure("saveAddress", err);
    }
    return { success: true as const, action: "saveAddress" as const };
  },

  discardFile: async ({ locals, request }) => {
    const user = requireUser(locals);
    const parsed = parseForm(discardFileSchema, await request.formData());
    if (!parsed.ok) {
      return fail(400, {
        action: "discardFile",
        errors: parsed.errors,
        values: {},
      });
    }
    try {
      await discardPaymentFile(user.id, parsed.data.id);
    } catch (err) {
      return ledgerFailure("discardFile", err);
    }
    return { success: true as const, action: "discardFile" as const };
  },
};
