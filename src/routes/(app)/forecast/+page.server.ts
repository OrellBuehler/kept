import { fail } from "@sveltejs/kit";
import type { z } from "zod";
import { requireUser } from "$lib/server/auth/guards";
import {
  accountSettingsInputSchema,
  createPlannedItem,
  deletePlannedItem,
  forecast,
  HORIZONS,
  idFormSchema,
  listAccountSettings,
  listPlannedItems,
  parseHorizon,
  PLANNED_SOURCE,
  plannedItemInputSchema,
  saveAccountSettings,
  updatePlannedItem,
} from "$lib/server/forecast";
import { parseForm, safeValues } from "$lib/server/forms";
import { localToday } from "$lib/server/ledger/balances";
import { ledgerFailure } from "$lib/server/ledger/http";
import { listRecurring } from "$lib/server/recurring";
import type { Actions, PageServerLoad, RequestEvent } from "./$types";

const plannedFields = [
  "label",
  "date",
  "direction",
  "amount",
  "accountId",
  "currency",
] as const;

export const load: PageServerLoad = async ({ locals, url }) => {
  const user = requireUser(locals);
  const today = localToday();
  const days = parseHorizon(url.searchParams.get("days"));
  const view = await forecast(user.id, today, days);
  const expected = new Set(
    view.items.filter((i) => i.source === PLANNED_SOURCE).map((i) => i.ref),
  );
  return {
    today,
    days,
    horizons: HORIZONS,
    forecast: view,
    /** Detected recurring payments that wait for a decision, so they do not count. */
    suggestedRecurring: (await listRecurring(user.id, today)).filter(
      (s) => s.status === "suggested" && !s.accountClosed,
    ).length,
    planned: (await listPlannedItems(user.id)).map((p) => ({
      ...p,
      /** Its date has passed and it no longer counts. */
      over: p.date < today && !expected.has(p.id),
    })),
    settings: await listAccountSettings(user.id),
  };
};

function formAction<S extends z.ZodType>(
  action: string,
  schema: S,
  fields: readonly string[],
  run: (userId: string, data: z.output<S>) => unknown,
) {
  return async ({ locals, request }: RequestEvent) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, fields);
    const parsed = parseForm(schema, form);
    if (!parsed.ok) {
      return fail(400, { action, errors: parsed.errors, values });
    }
    try {
      await run(user.id, parsed.data);
      return { success: true as const, action };
    } catch (err) {
      return ledgerFailure(action, err, values);
    }
  };
}

export const actions = {
  createPlanned: formAction(
    "createPlanned",
    plannedItemInputSchema,
    plannedFields,
    (userId, data) => createPlannedItem(userId, data),
  ),
  updatePlanned: formAction(
    "updatePlanned",
    plannedItemInputSchema.and(idFormSchema("id")),
    ["id", ...plannedFields],
    (userId, { id, ...input }) => updatePlannedItem(userId, id, input),
  ),
  deletePlanned: formAction(
    "deletePlanned",
    idFormSchema("id"),
    ["id"],
    (userId, { id }) => deletePlannedItem(userId, id),
  ),
  saveSettings: formAction(
    "saveSettings",
    accountSettingsInputSchema,
    ["accountId", "threshold", "defaultPayment"],
    (userId, data) => saveAccountSettings(userId, data),
  ),
} satisfies Actions;
