import { fail } from "@sveltejs/kit";
import type { z } from "zod";
import { requireUser } from "$lib/server/auth/guards";
import { parseForm, safeValues } from "$lib/server/forms";
import {
  createGoal,
  deleteGoal,
  goalInputSchema,
  goalsOverview,
  idFormSchema,
  updateGoal,
} from "$lib/server/goals";
import { localToday } from "$lib/server/ledger/balances";
import { ledgerFailure } from "$lib/server/ledger/http";
import type { Actions, PageServerLoad, RequestEvent } from "./$types";

const goalFields = ["name", "accountId", "target", "targetDate"] as const;

export const load: PageServerLoad = async ({ locals }) => {
  const user = requireUser(locals);
  const today = localToday();
  return { today, ...(await goalsOverview(user.id, today)) };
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
  create: formAction("create", goalInputSchema, goalFields, (userId, data) =>
    createGoal(userId, data),
  ),
  update: formAction(
    "update",
    goalInputSchema.and(idFormSchema("id")),
    ["id", ...goalFields],
    (userId, { id, ...input }) => updateGoal(userId, id, input),
  ),
  delete: formAction("delete", idFormSchema("id"), ["id"], (userId, { id }) =>
    deleteGoal(userId, id),
  ),
} satisfies Actions;
