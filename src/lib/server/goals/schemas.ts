import { z } from "zod";
import { dateSchema, idSchema, optionalOf } from "$lib/server/ledger/schemas";

export { idFormSchema } from "$lib/server/ledger/schemas";

/** The target stays text here: its decimals depend on the account's currency. */
export const goalInputSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, "Name is required.")
    .max(100, "Name must be at most 100 characters."),
  accountId: idSchema,
  target: z.string().trim().min(1, "Enter an amount."),
  targetDate: optionalOf(dateSchema),
});
export type GoalFormInput = z.output<typeof goalInputSchema>;
