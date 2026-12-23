import { fail } from "@sveltejs/kit";
import type { PensionPageData } from "$lib/pension-types";
import { requireUser } from "$lib/server/auth/guards";
import { parseForm, safeValues } from "$lib/server/forms";
import { localToday } from "$lib/server/ledger";
import { ledgerFailure } from "$lib/server/ledger/http";
import { idFormSchema } from "$lib/server/ledger/schemas";
import {
  deleteCertificate,
  parseCertificateForm,
  parsePensionQuery,
  parseProfileForm,
  pensionOverview,
  saveCertificate,
  saveProfile,
} from "$lib/server/pension";
import type { Actions, PageServerLoad } from "./$types";

const certificateFields = [
  "id",
  "accountId",
  "accountName",
  "asOf",
  "savings",
  "projected",
  "interest",
  "yearlyPension",
  "maxBuyIn",
  "homeWithdrawal",
] as const;
const profileFields = [
  "birthMonth",
  "ahvSource",
  "ahvMonthly",
  "ahvIncome",
  "ahvMissingYears",
  "monthlySpending",
] as const;

export const load: PageServerLoad = async ({
  locals,
  url,
}): Promise<PensionPageData> => {
  const user = requireUser(locals);
  return pensionOverview(
    user.id,
    localToday(),
    parsePensionQuery(url.searchParams),
  );
};

export const actions: Actions = {
  saveCertificate: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, certificateFields);
    const parsed = parseCertificateForm(form);
    if (!parsed.ok) {
      return fail(400, {
        action: "saveCertificate",
        errors: parsed.errors,
        values,
      });
    }
    try {
      const saved = await saveCertificate(user.id, parsed.data);
      return {
        success: true as const,
        action: "saveCertificate" as const,
        ...saved,
      };
    } catch (err) {
      return ledgerFailure("saveCertificate", err, values);
    }
  },

  deleteCertificate: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, ["id"]);
    const parsed = parseForm(idFormSchema("id"), form);
    if (!parsed.ok) {
      return fail(400, {
        action: "deleteCertificate",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await deleteCertificate(user.id, parsed.data.id);
      return { success: true as const, action: "deleteCertificate" as const };
    } catch (err) {
      return ledgerFailure("deleteCertificate", err, values);
    }
  },

  saveProfile: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, profileFields);
    const parsed = parseProfileForm(form);
    if (!parsed.ok) {
      return fail(400, {
        action: "saveProfile",
        errors: parsed.errors,
        values,
      });
    }
    try {
      await saveProfile(user.id, parsed.data);
      return { success: true as const, action: "saveProfile" as const };
    } catch (err) {
      return ledgerFailure("saveProfile", err, values);
    }
  },
};
