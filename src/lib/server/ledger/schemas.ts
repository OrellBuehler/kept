import { z } from "zod";
import {
  ACCOUNT_TYPES,
  MAX_SPLIT_NOTE,
  MAX_SPLIT_PARTS,
  NOTICE_ACCOUNT_TYPES,
  WITHDRAWAL_PERIODS,
} from "$lib/ledger-types";
import {
  currencyExponent,
  FULL_SHARE_BPS,
  minor,
  parseAmount,
  parseSharePercent,
  type Minor,
} from "$lib/money";
import { isValidIban, normalizeIban } from "$lib/iban";
import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";

const checkbox = z
  .string()
  .optional()
  .transform((v) => v === "on" || v === "true" || v === "1");

/** Blank or missing form fields become null; everything else goes through `schema`. */
export function optionalOf<S extends z.ZodType>(schema: S) {
  return z.preprocess(
    (v) =>
      v === undefined || (typeof v === "string" && v.trim() === "") ? null : v,
    schema.nullable(),
  ) as z.ZodType<z.output<S> | null>;
}

export const optionalText = (max: number, label: string) =>
  optionalOf(
    z.string().trim().max(max, `${label} must be at most ${max} characters.`),
  );

export function isRealDate(value: string): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!m) return false;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const date = new Date(Date.UTC(y, mo - 1, d));
  return (
    date.getUTCFullYear() === y &&
    date.getUTCMonth() === mo - 1 &&
    date.getUTCDate() === d
  );
}

export const dateSchema = z
  .string()
  .trim()
  .refine(isRealDate, "Enter a date as YYYY-MM-DD.");
export const optionalDate = optionalOf(dateSchema);

export const currencySchema = z
  .string()
  .trim()
  .transform((v) => v.toUpperCase())
  .pipe(z.string().regex(/^[A-Z]{3}$/, "Enter a 3-letter currency code."));

export const ibanSchema = z
  .string()
  .transform(normalizeIban)
  .refine(isValidIban, "Enter a valid IBAN.");
export const optionalIban = optionalOf(ibanSchema);

export const idSchema = z.string().trim().min(1, "Required.");
export const idFormSchema = <K extends string>(field: K) =>
  z.object({ [field]: idSchema } as Record<K, typeof idSchema>);

type MoneyResult = { ok: true; value: Minor } | { ok: false; message: string };

export function parseMoneyInput(value: string, currency: string): MoneyResult {
  try {
    return { ok: true, value: parseAmount(value, currencyExponent(currency)) };
  } catch (err) {
    if (err instanceof SyntaxError) {
      return { ok: false, message: "Enter a valid amount, e.g. 12.50." };
    }
    if (err instanceof RangeError) {
      return {
        ok: false,
        message: "Amount has too many decimal places or is too large.",
      };
    }
    throw err;
  }
}

export function amountField(
  currency: string,
  opts: { nonZero?: boolean } = {},
) {
  return z.string().transform((v, ctx) => {
    const r = parseMoneyInput(v, currency);
    if (!r.ok) {
      ctx.issues.push({ code: "custom", message: r.message, input: v });
      return z.NEVER;
    }
    if (opts.nonZero && r.value === 0) {
      ctx.issues.push({
        code: "custom",
        message: "Amount must not be zero.",
        input: v,
      });
      return z.NEVER;
    }
    return r.value;
  });
}

/** An absolute http(s) URL, at most 300 characters; blank becomes null. */
export const optionalWebUrl = optionalOf(
  z
    .string()
    .trim()
    .max(300, "The link must be at most 300 characters.")
    .refine((v) => {
      try {
        const u = new URL(v);
        return (
          (u.protocol === "https:" || u.protocol === "http:") && u.host !== ""
        );
      } catch {
        return false;
      }
    }, "Enter a full web address starting with https://."),
);

// --- institutions ---------------------------------------------------------

export const institutionInputSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, "Name is required.")
    .max(80, "Name must be at most 80 characters."),
  bic: optionalOf(
    z
      .string()
      .trim()
      .transform((v) => v.toUpperCase())
      .pipe(
        z
          .string()
          .regex(
            /^[A-Z]{4}[A-Z]{2}[A-Z0-9]{2}([A-Z0-9]{3})?$/,
            "BIC must be 8 or 11 characters.",
          ),
      ),
  ),
  color: optionalOf(
    z
      .string()
      .trim()
      .regex(/^#[0-9a-fA-F]{6}$/, "Color must look like #1a2b3c.")
      .transform((v) => v.toLowerCase()),
  ),
  websiteUrl: optionalWebUrl,
});
/** `websiteUrl` may be left out by callers that predate it: a create stores no link, an update keeps the stored one. */
export type InstitutionInput = Omit<
  z.output<typeof institutionInputSchema>,
  "websiteUrl"
> & { websiteUrl?: string | null };

// --- accounts -------------------------------------------------------------

export const accountInputSchema = z
  .object({
    institutionId: optionalOf(idSchema),
    name: z
      .string()
      .trim()
      .min(1, "Name is required.")
      .max(80, "Name must be at most 80 characters."),
    type: z.enum(ACCOUNT_TYPES, "Choose an account type."),
    currency: currencySchema,
    iban: optionalIban,
    openingBalance: z.string().optional(),
    openingDate: optionalDate,
    /** "My share" as a percentage; blank means 100. */
    share: z.string().optional(),
    sharedWith: optionalText(80, "Shared with"),
    /** Pillar 3a only: the provider's contract number. */
    contractNumber: optionalText(60, "Contract number"),
    /** The account's web portal link. */
    websiteUrl: optionalWebUrl,
    /**
     * The IBAN to pay into when the account has none of its own: a pillar 3a
     * QR-IBAN, or the IBAN an e-money or card account is topped up through.
     */
    depositIban: optionalIban,
    /**
     * Posted (as "1") by forms that show the top-up IBAN of an account that is
     * not a pillar 3a account. Without it a missing `depositIban` leaves the
     * stored value alone: clients that only know the pillar 3a field do not send it.
     */
    depositIbanField: z.string().optional(),
    /** Months of notice before the balance can be withdrawn. */
    noticeMonths: optionalOf(
      z
        .string()
        .trim()
        .regex(/^\d{1,2}$/, "Enter a whole number of months.")
        .transform(Number)
        .pipe(
          z
            .number()
            .min(1, "Enter 1 to 60 months.")
            .max(60, "Enter 1 to 60 months."),
        ),
    ),
    /** Amount that can be withdrawn without notice per period. */
    freeWithdrawal: z.string().optional(),
    freeWithdrawalPeriod: optionalOf(
      z.enum(WITHDRAWAL_PERIODS, "Choose month or year."),
    ),
    sortOrder: optionalOf(
      z
        .string()
        .trim()
        .regex(/^-?\d{1,6}$/, "Enter a whole number.")
        .transform(Number),
    ),
    /** Create the counter-transaction here when another account shows a transfer to this IBAN. */
    fillFromTransfers: z.string().optional(),
    /**
     * Posted (as "1") by forms that show the toggle: an unchecked checkbox sends
     * nothing, so only with this marker does a missing `fillFromTransfers` mean off.
     * Without it the field is left alone: the stored value stays, a new account gets off.
     */
    fillFromTransfersField: z.string().optional(),
    /** Trades reduce (buys) or increase (sells) the cash balance. Investment accounts, or accounts with trades. */
    tradesMoveCash: checkbox,
    /**
     * Posted (as "1") after the user confirmed that turning `fillFromTransfers`
     * off deletes the account's mirrors; the server refuses the change without it.
     */
    confirmRemoveMirrors: checkbox,
  })
  .transform((v, ctx) => {
    const raw = v.openingBalance?.trim() ?? "";
    let openingBalance = minor(0);
    if (raw !== "") {
      const r = parseMoneyInput(raw, v.currency);
      if (!r.ok) {
        ctx.issues.push({
          code: "custom",
          message: r.message,
          input: raw,
          path: ["openingBalance"],
        });
        return z.NEVER;
      }
      openingBalance = r.value;
    }
    let shareBps = FULL_SHARE_BPS;
    const {
      share,
      fillFromTransfers,
      fillFromTransfersField,
      depositIbanField,
      ...rest
    } = v;
    const fillRequested =
      fillFromTransfers !== undefined
        ? ["on", "true", "1"].includes(fillFromTransfers)
        : fillFromTransfersField !== undefined
          ? false
          : undefined;
    const pillar3a = v.type === "pillar_3a";
    const depositPosted = pillar3a || depositIbanField !== undefined;
    if (
      !pillar3a &&
      depositPosted &&
      v.depositIban !== null &&
      v.depositIban === v.iban
    ) {
      ctx.issues.push({
        code: "custom",
        message:
          "The top-up IBAN is for an IBAN that is not the account's own. Leave it empty when it is the same.",
        input: v.depositIban,
        path: ["depositIban"],
      });
      return z.NEVER;
    }
    if (pillar3a && v.currency !== PILLAR_3A_CURRENCY) {
      ctx.issues.push({
        code: "custom",
        message: "A pillar 3a account must be in CHF.",
        input: v.currency,
        path: ["currency"],
      });
      return z.NEVER;
    }
    const rawShare = pillar3a ? "" : (share?.trim() ?? "");
    if (rawShare !== "") {
      try {
        shareBps = parseSharePercent(rawShare);
      } catch (err) {
        if (!(err instanceof SyntaxError || err instanceof RangeError)) {
          throw err;
        }
        ctx.issues.push({
          code: "custom",
          message: "Enter a share above 0 and up to 100, e.g. 50 or 33.33.",
          input: rawShare,
          path: ["share"],
        });
        return z.NEVER;
      }
    }
    const noticeApplies = NOTICE_ACCOUNT_TYPES.includes(v.type);
    const noticeMonths = noticeApplies ? v.noticeMonths : null;
    let freeWithdrawal: Minor | null = null;
    let freeWithdrawalPeriod = noticeApplies ? v.freeWithdrawalPeriod : null;
    const rawFree = noticeApplies ? (v.freeWithdrawal?.trim() ?? "") : "";
    if (rawFree !== "") {
      const r = parseMoneyInput(rawFree, v.currency);
      if (!r.ok) {
        ctx.issues.push({
          code: "custom",
          message: r.message,
          input: rawFree,
          path: ["freeWithdrawal"],
        });
        return z.NEVER;
      }
      if (r.value < 0) {
        ctx.issues.push({
          code: "custom",
          message: "The free withdrawal must not be negative.",
          input: rawFree,
          path: ["freeWithdrawal"],
        });
        return z.NEVER;
      }
      // Zero means no free amount.
      freeWithdrawal = r.value === 0 ? null : r.value;
    }
    if (freeWithdrawal !== null && noticeMonths === null) {
      ctx.issues.push({
        code: "custom",
        message: "A free withdrawal needs a notice period.",
        input: rawFree,
        path: ["freeWithdrawal"],
      });
      return z.NEVER;
    }
    if (freeWithdrawal !== null && freeWithdrawalPeriod === null) {
      ctx.issues.push({
        code: "custom",
        message: "Choose whether the free withdrawal is per month or per year.",
        input: rawFree,
        path: ["freeWithdrawalPeriod"],
      });
      return z.NEVER;
    }
    if (freeWithdrawal === null) freeWithdrawalPeriod = null;
    if (noticeMonths === null) {
      freeWithdrawal = null;
      freeWithdrawalPeriod = null;
    }
    return {
      ...rest,
      noticeMonths,
      freeWithdrawal,
      freeWithdrawalPeriod,
      contractNumber: pillar3a ? rest.contractNumber : null,
      depositIban: depositPosted ? rest.depositIban : undefined,
      sharedWith: pillar3a ? null : rest.sharedWith,
      fillFromTransfers: pillar3a ? false : fillRequested,
      tradesMoveCash: pillar3a ? false : rest.tradesMoveCash,
      openingBalance,
      shareBps,
    };
  });
export type ParsedAccountInput = z.output<typeof accountInputSchema>;
/**
 * What the ledger takes to create or update an account; `confirmRemoveMirrors` only matters to updates.
 * A left-out `websiteUrl` creates no link and keeps the stored one on update.
 */
export type AccountInput = Omit<
  ParsedAccountInput,
  "confirmRemoveMirrors" | "websiteUrl"
> & { websiteUrl?: string | null };

// --- transactions ---------------------------------------------------------

const transactionTextFields = {
  counterpartyName: optionalText(140, "Counterparty"),
  counterpartyIban: optionalIban,
  description: optionalText(500, "Description"),
  reference: optionalText(35, "Reference"),
  note: optionalText(1000, "Note"),
};

/** Manual transaction; the amount is in the account's currency. */
export function transactionInputSchema(currency: string) {
  return z.object({
    bookingDate: dateSchema,
    valueDate: optionalDate,
    amount: amountField(currency, { nonZero: true }),
    ...transactionTextFields,
  });
}
export type TransactionInput = z.output<
  ReturnType<typeof transactionInputSchema>
>;

/** Set by a client that may send the same payment again, so that it is saved once. */
export const requestIdSchema = z.object({
  requestId: z.uuid("This is not a request id.").optional(),
});

/** Imported transactions can only have their note edited. */
export const transactionNoteSchema = z.object({
  note: transactionTextFields.note,
});
export type TransactionNoteInput = z.output<typeof transactionNoteSchema>;

// --- snapshots ------------------------------------------------------------

export function snapshotInputSchema(currency: string) {
  return z.object({
    date: dateSchema,
    amount: amountField(currency),
    note: optionalText(1000, "Note"),
  });
}
export type SnapshotInput = z.output<ReturnType<typeof snapshotInputSchema>>;

// --- list filters ---------------------------------------------------------

export interface TransactionFilters {
  from?: string;
  to?: string;
  q?: string;
  minAmount?: Minor;
  maxAmount?: Minor;
  /** Compared with the absolute amount, so money in and out alike. */
  atLeast?: Minor;
  atMost?: Minor;
}

/** Decimals an amount bound may have; more than any currency's minor unit. */
const PRECISION = 4;

/** A decimal bound in the minor units of `currency`: a min rounds up, a max rounds down. */
export function boundIn(
  raw: string,
  currency: string,
  edge: "min" | "max",
): Minor {
  const exponent = Math.min(currencyExponent(currency), PRECISION);
  const scale = 10 ** (PRECISION - exponent);
  const fine = parseAmount(raw, PRECISION);
  const remainder = fine % scale;
  const floor = (fine - remainder) / scale - (remainder < 0 ? 1 : 0);
  return minor(edge === "min" && remainder !== 0 ? floor + 1 : floor);
}

export function isAmountBound(raw: string): boolean {
  try {
    parseAmount(raw, PRECISION);
    return true;
  } catch (err) {
    if (err instanceof SyntaxError || err instanceof RangeError) return false;
    throw err;
  }
}

/** The text of an `atLeast`/`atMost` bound without its sign; null when it is no amount. */
export function plainAmountBound(raw: string): string | null {
  return isAmountBound(raw) ? raw.replace(/[+-]/, "") : null;
}

export const DEFAULT_PAGE_SIZE = 50;
export const MAX_PAGE_SIZE = 200;

export interface ParsedListQuery {
  filters: TransactionFilters;
  /** Raw values as typed, for re-filling the filter form. */
  raw: {
    from: string;
    to: string;
    q: string;
    min: string;
    max: string;
    atLeast: string;
    atMost: string;
  };
  /** Invalid filters are ignored and reported here, keyed by param name. */
  errors: Record<string, string[]>;
  page: number;
  pageSize: number;
}

export function parseListQuery(
  params: URLSearchParams,
  currency: string,
  defaultPageSize: number = DEFAULT_PAGE_SIZE,
): ParsedListQuery {
  const get = (k: string) => params.get(k)?.trim() ?? "";
  const raw = {
    from: get("from"),
    to: get("to"),
    q: get("q"),
    min: get("min"),
    max: get("max"),
    atLeast: get("atLeast"),
    atMost: get("atMost"),
  };
  const filters: TransactionFilters = {};
  const errors: Record<string, string[]> = {};

  for (const key of ["from", "to"] as const) {
    if (raw[key] === "") continue;
    const r = dateSchema.safeParse(raw[key]);
    if (r.success) filters[key] = r.data;
    else errors[key] = [r.error.issues[0]!.message];
  }
  if (raw.q !== "") filters.q = raw.q.slice(0, 200);
  for (const [param, key] of [
    ["min", "minAmount"],
    ["max", "maxAmount"],
  ] as const) {
    if (raw[param] === "") continue;
    const r = parseMoneyInput(raw[param], currency);
    if (r.ok) filters[key] = r.value;
    else errors[param] = [r.message];
  }
  for (const [key, edge] of [
    ["atLeast", "min"],
    ["atMost", "max"],
  ] as const) {
    if (raw[key] === "") continue;
    const bound = plainAmountBound(raw[key]);
    if (bound !== null) filters[key] = boundIn(bound, currency, edge);
    else errors[key] = ["Enter a valid amount, e.g. 12.50."];
  }

  const int = (k: string, fallback: number) => {
    const v = get(k);
    return /^\d{1,6}$/.test(v) ? Number(v) : fallback;
  };
  const page = Math.max(1, int("page", 1));
  const pageSize = Math.min(
    MAX_PAGE_SIZE,
    Math.max(1, int("pageSize", defaultPageSize)),
  );
  return { filters, raw, errors, page, pageSize };
}

// --- split payments -------------------------------------------------------

/**
 * The parts of a payment as three repeated fields in the same order:
 * `partCategoryId`, `partAmount` (without sign, in the account's currency) and
 * `partNote`. Rows with all three blank are ignored.
 */
export function splitPartsSchema(currency: string) {
  return z
    .object({
      partCategoryId: z.array(z.string().trim()),
      partAmount: z.array(z.string().trim()),
      partNote: z.array(z.string().trim()),
    })
    .transform(({ partCategoryId, partAmount, partNote }, ctx) => {
      const fail = (field: string, message: string) => {
        ctx.issues.push({
          code: "custom",
          message,
          path: [field],
          input: undefined,
        });
      };
      const parts: {
        categoryId: string;
        amount: Minor;
        note: string | null;
      }[] = [];
      const rows = Math.max(partCategoryId.length, partAmount.length);
      for (let i = 0; i < rows; i++) {
        const categoryId = partCategoryId[i] ?? "";
        const raw = partAmount[i] ?? "";
        const note = partNote[i] ?? "";
        if (categoryId === "" && raw === "" && note === "") continue;
        if (categoryId === "") fail("partCategoryId", "Choose a category.");
        if (note.length > MAX_SPLIT_NOTE) {
          fail(
            "partNote",
            `Note must be at most ${MAX_SPLIT_NOTE} characters.`,
          );
        }
        const amount = parseMoneyInput(raw, currency);
        if (!amount.ok) fail("partAmount", amount.message);
        else if (amount.value <= 0) {
          fail("partAmount", "Enter an amount above zero.");
        } else {
          parts.push({ categoryId, amount: amount.value, note: note || null });
        }
      }
      if (parts.length > MAX_SPLIT_PARTS) {
        fail("form", `A payment can have at most ${MAX_SPLIT_PARTS} parts.`);
      }
      return parts;
    });
}
