import { z } from "zod";
import { minor, parseAmount, type Minor } from "$lib/money";
import {
  DEFAULT_INTEREST_BPS,
  EARLIEST_PENSION_AGE,
  FULL_CONTRIBUTION_YEARS,
  PENSION_CURRENCY,
  REFERENCE_AGE,
  type EarlyRetirement,
} from "$lib/pension";
import { PENSION_AHV_SOURCES, type PensionAhvSource } from "$lib/pension-types";
import {
  formToObject,
  type FormErrors,
  type ParsedForm,
} from "$lib/server/forms";
import { localToday } from "$lib/server/ledger/balances";
import {
  dateSchema,
  idSchema,
  optionalOf,
  parseMoneyInput,
} from "$lib/server/ledger/schemas";

const MAX_INTEREST_BPS = 1_000;
const WHOLE_SHARE_BPS = 10_000;

/** "1.25" or "25 %" in hundredths of a percent, without floats. */
function percent(max: number, message: string) {
  return z.string().transform((v, ctx) => {
    try {
      const bps = parseAmount(v.replace(/\s*%\s*$/, ""), 2);
      if (bps >= 0 && bps <= max) return bps as number;
    } catch (err) {
      if (!(err instanceof SyntaxError || err instanceof RangeError)) throw err;
    }
    ctx.issues.push({ code: "custom", message, input: v });
    return z.NEVER;
  });
}

const amount = z.string().transform((v, ctx) => {
  const parsed = parseMoneyInput(v, PENSION_CURRENCY);
  if (parsed.ok && parsed.value >= 0) return parsed.value;
  ctx.issues.push({
    code: "custom",
    message: parsed.ok ? "The amount must not be negative." : parsed.message,
    input: v,
  });
  return z.NEVER;
});

/** A field that was not sent reads like a blank one. */
const required = <S extends z.ZodType>(schema: S) =>
  z.preprocess((v) => v ?? "", schema) as z.ZodType<z.output<S>>;

/** Zero says the same as leaving the field empty. */
const noneIfZero = (value: Minor | null): Minor | null => value || null;

// --- certificates ----------------------------------------------------------

export interface CertificateInput {
  /** Null for a new certificate. */
  id: string | null;
  /** Null when the account is to be created from `accountName`. */
  accountId: string | null;
  accountName: string | null;
  asOf: string;
  savings: Minor;
  projected: Minor;
  interestBps: number;
  yearlyPension: Minor | null;
  maxBuyIn: Minor | null;
  homeWithdrawal: Minor | null;
  early: EarlyRetirement[];
}

const certificateSchema = z.object({
  id: optionalOf(idSchema),
  accountId: optionalOf(idSchema),
  accountName: optionalOf(
    z.string().trim().max(80, "Name must be at most 80 characters."),
  ),
  asOf: required(dateSchema),
  savings: required(amount),
  projected: required(
    amount.refine((v) => v > 0, "Enter the projected savings at 65."),
  ),
  interest: optionalOf(
    percent(
      MAX_INTEREST_BPS,
      "Enter an interest from 0 to 10 percent, e.g. 1.25.",
    ),
  ),
  yearlyPension: optionalOf(amount),
  maxBuyIn: optionalOf(amount),
  homeWithdrawal: optionalOf(amount),
});

const AGE_MESSAGE = `Enter an age from ${EARLIEST_PENSION_AGE} to ${REFERENCE_AGE - 1}.`;

const earlySchema = z.object({
  earlyAge: z
    .string()
    .trim()
    .regex(/^\d{2}$/, AGE_MESSAGE)
    .transform(Number)
    .pipe(
      z
        .number()
        .min(EARLIEST_PENSION_AGE, AGE_MESSAGE)
        .max(REFERENCE_AGE - 1, AGE_MESSAGE),
    ),
  earlyCapital: amount.refine((v) => v > 0, "Enter the savings at this age."),
  earlyPension: optionalOf(amount),
});

const EARLY_FIELDS = ["earlyAge", "earlyCapital", "earlyPension"] as const;

function addError(errors: FormErrors, field: string, message: string) {
  (errors[field] ??= []).push(message);
}

function collect(errors: FormErrors, error: z.ZodError) {
  for (const issue of error.issues) {
    addError(errors, String(issue.path[0] ?? "form"), issue.message);
  }
}

/** The repeated `earlyAge`, `earlyCapital` and `earlyPension` fields, row by row; empty rows are skipped. */
function parseEarly(form: FormData, errors: FormErrors): EarlyRetirement[] {
  const columns = EARLY_FIELDS.map((f) =>
    form.getAll(f).map((v) => (typeof v === "string" ? v : "")),
  );
  const count = Math.max(...columns.map((c) => c.length));
  const early: EarlyRetirement[] = [];
  for (let i = 0; i < count; i++) {
    const [age = "", capital = "", pension = ""] = columns.map((c) => c[i]);
    if ([age, capital, pension].every((v) => v.trim() === "")) continue;
    const row = earlySchema.safeParse({
      earlyAge: age,
      earlyCapital: capital,
      earlyPension: pension,
    });
    if (!row.success) {
      collect(errors, row.error);
    } else if (early.some((e) => e.age === row.data.earlyAge)) {
      addError(errors, "earlyAge", "Enter each age only once.");
    } else {
      early.push({
        age: row.data.earlyAge,
        capital: row.data.earlyCapital,
        yearlyPension: noneIfZero(row.data.earlyPension),
      });
    }
  }
  return early.sort((a, b) => a.age - b.age);
}

export function parseCertificateForm(
  form: FormData,
): ParsedForm<CertificateInput> {
  const errors: FormErrors = {};
  const parsed = certificateSchema.safeParse(formToObject(form));
  if (!parsed.success) collect(errors, parsed.error);
  const early = parseEarly(form, errors);
  if (!parsed.success) return { ok: false, errors };

  const { interest, ...data } = parsed.data;
  if (data.accountId === null && !data.accountName) {
    addError(errors, "accountId", "Choose an account or name a new one.");
  }
  const yearlyPension = noneIfZero(data.yearlyPension);
  // The calculation reads only the early values that are of the same kind as the pension at 65.
  if (yearlyPension === null) {
    if (early.some((e) => e.yearlyPension !== null)) {
      addError(
        errors,
        "earlyPension",
        "Leave the pension empty: the certificate has no yearly pension at 65.",
      );
    }
  } else if (early.some((e) => e.yearlyPension === null)) {
    addError(
      errors,
      "earlyPension",
      "Enter the yearly pension at every earlier age too.",
    );
  }
  if (Object.keys(errors).length > 0) return { ok: false, errors };
  return {
    ok: true,
    data: {
      ...data,
      interestBps: interest ?? DEFAULT_INTEREST_BPS,
      yearlyPension,
      early,
    },
  };
}

// --- profile ---------------------------------------------------------------

export interface ProfileInput {
  birthMonth: string | null;
  ahvSource: PensionAhvSource | null;
  ahvMonthly: Minor | null;
  ahvIncome: Minor | null;
  ahvMissingYears: number;
  monthlySpending: Minor | null;
}

function isBirthMonth(value: string): boolean {
  return (
    /^\d{4}-(0[1-9]|1[0-2])$/.test(value) &&
    value >= "1900-01" &&
    value <= localToday().slice(0, 7)
  );
}

const MISSING_YEARS_MESSAGE = `Enter a number of years from 0 to ${FULL_CONTRIBUTION_YEARS}.`;

const profileSchema = z.object({
  birthMonth: optionalOf(
    z
      .string()
      .trim()
      .refine(isBirthMonth, "Enter your birth month, e.g. 1985-04."),
  ),
  ahvSource: optionalOf(
    z.enum(PENSION_AHV_SOURCES, "Choose how to fill in your AHV pension."),
  ),
  ahvMonthly: optionalOf(amount),
  ahvIncome: optionalOf(amount),
  ahvMissingYears: optionalOf(
    z
      .string()
      .trim()
      .regex(/^\d{1,2}$/, MISSING_YEARS_MESSAGE)
      .transform(Number)
      .pipe(z.number().max(FULL_CONTRIBUTION_YEARS, MISSING_YEARS_MESSAGE)),
  ),
  monthlySpending: optionalOf(amount),
});

/** The whole "You" form; what belongs to another way of filling in the AHV is dropped. */
export function parseProfileForm(form: FormData): ParsedForm<ProfileInput> {
  const raw = formToObject(form);
  if (raw.ahvSource !== "amount") delete raw.ahvMonthly;
  if (raw.ahvSource !== "estimate") {
    delete raw.ahvIncome;
    delete raw.ahvMissingYears;
  }
  const errors: FormErrors = {};
  const parsed = profileSchema.safeParse(raw);
  if (!parsed.success) {
    collect(errors, parsed.error);
    return { ok: false, errors };
  }
  const data = parsed.data;
  if (data.ahvSource === "amount" && data.ahvMonthly === null) {
    addError(errors, "ahvMonthly", "Enter your monthly AHV pension.");
  }
  if (data.ahvSource === "estimate" && data.ahvIncome === null) {
    addError(errors, "ahvIncome", "Enter your average yearly income.");
  }
  if (Object.keys(errors).length > 0) return { ok: false, errors };
  return {
    ok: true,
    data: {
      ...data,
      ahvMissingYears: data.ahvMissingYears ?? 0,
      monthlySpending: noneIfZero(data.monthlySpending),
    },
  };
}

// --- query -----------------------------------------------------------------

export interface PensionQuery {
  age: number | null;
  lumpBps: number;
  buyIn: Minor;
}

const querySchema = z.object({
  age: z
    .string()
    .regex(/^\d{2}$/)
    .transform(Number)
    .nullable()
    .catch(null),
  lump: percent(WHOLE_SHARE_BPS, "Enter a share from 0 to 100.").catch(0),
  buyIn: amount.catch(minor(0)),
});

/** `age`, `lump` (percent) and `buyIn` (an amount); what does not parse is the default. */
export function parsePensionQuery(params: URLSearchParams): PensionQuery {
  const { age, lump, buyIn } = querySchema.parse({
    age: params.get("age"),
    lump: params.get("lump"),
    buyIn: params.get("buyIn"),
  });
  return { age, lumpBps: lump, buyIn };
}
