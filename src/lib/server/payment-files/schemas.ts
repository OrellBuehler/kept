import { z } from "zod";
import { creditorAddressShape } from "$lib/server/bills/schemas";
import { idSchema, optionalDate } from "$lib/server/ledger/schemas";
import { paymentText } from "./pain001";

export const MAX_FILE_BILLS = 200;

export const billIdsSchema = z
  .array(idSchema)
  .transform((ids) => [...new Set(ids)])
  .pipe(
    z
      .array(z.string())
      .min(1, "Choose at least one bill.")
      .max(MAX_FILE_BILLS, `Choose at most ${MAX_FILE_BILLS} bills.`),
  );

export const paymentFileSchema = z
  .object({
    accountId: idSchema,
    billIds: billIdsSchema,
    /** Bills the user agreed to pay although they are in a file already. */
    repeatBillIds: z.array(idSchema).default([]),
    debtorName: z
      .string()
      .trim()
      .min(1, "Enter your name.")
      .max(70, "Your name must be at most 70 characters.")
      .refine(
        (v) => v === "" || paymentText(v, 70) !== "",
        "Banks only accept Latin letters. Write your name with those.",
      ),
    when: z.enum(["due", "date"]),
    date: optionalDate,
  })
  .superRefine((v, ctx) => {
    if (v.when === "date" && v.date === null) {
      ctx.addIssue({
        code: "custom",
        message: "Choose a date.",
        path: ["date"],
      });
    }
  });

export type PaymentFileInput = z.output<typeof paymentFileSchema>;

export const saveAddressSchema = z.object({
  billId: idSchema,
  /** The IBAN the page showed; the address belongs to no other. */
  creditorIban: z.string().default(""),
  ...creditorAddressShape,
  creditorTown: creditorAddressShape.creditorTown.refine(
    (v) => v !== null,
    "Enter the town.",
  ),
  creditorCountry: creditorAddressShape.creditorCountry.refine(
    (v) => v !== null,
    "Enter the country.",
  ),
});

export const fillAddressesSchema = z.object({ billIds: billIdsSchema });

export const discardFileSchema = z.object({ id: idSchema });
