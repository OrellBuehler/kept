import { DATE_FORMATS } from "$lib/import-constants";
import type { DetectedColumn } from "$lib/server/importers/csv";
import type { CsvMappingProfileInput } from "$lib/server/importers/mapping";

export type AmountMode = NonNullable<CsvMappingProfileInput["amountMode"]>;
export type ColumnField = keyof NonNullable<CsvMappingProfileInput["columns"]>;
export type SingleField = Exclude<ColumnField, "description">;
export type DateFormat = (typeof DATE_FORMATS)[number];

/** The columns a setup uses, as the form holds them: "" means none. */
export interface Choices {
  columns: Record<SingleField, string>;
  description: string[];
}

export const SINGLE_FIELDS: SingleField[] = [
  "bookingDate",
  "valueDate",
  "amount",
  "credit",
  "debit",
  "indicator",
  "currency",
  "originalAmount",
  "originalCurrency",
  "counterpartyName",
  "counterpartyIban",
  "reference",
  "externalId",
  "balance",
];

export const MODE_COLUMNS: Record<AmountMode, SingleField[]> = {
  single: ["amount"],
  single_with_indicator: ["amount", "indicator"],
  split: ["credit", "debit"],
};

const AMOUNT_FIELDS: ColumnField[] = ["amount", "credit", "debit", "indicator"];
const REQUIRED_FIELDS: ColumnField[] = ["bookingDate", "amount", "indicator"];

export const usesField = (field: ColumnField, mode: AmountMode) =>
  !AMOUNT_FIELDS.includes(field) ||
  (MODE_COLUMNS[mode] as ColumnField[]).includes(field);

const FIELD_WORDS: Record<ColumnField, string> = {
  bookingDate: "the date",
  valueDate: "the value date",
  amount: "the amount",
  credit: "money in",
  debit: "money out",
  indicator: "in or out",
  currency: "the currency",
  originalAmount: "the original amount",
  originalCurrency: "the original currency",
  counterpartyName: "who you paid or were paid by",
  counterpartyIban: "their IBAN",
  description: "the description",
  reference: "the payment reference",
  externalId: "the bank's own ID",
  balance: "the balance",
};

/** The server compares a header with a setup's column name this way. */
const normalize = (s: string) => s.replace(/\s+/g, " ").trim().toLowerCase();

export function hasColumn(
  ref: string,
  detected: DetectedColumn[],
  byIndex: boolean,
): boolean {
  if (byIndex) return /^\d+$/.test(ref) && Number(ref) < detected.length;
  return detected.some((c) => normalize(c.name) === normalize(ref));
}

/** A column a setup names and the file does not have. */
export interface ColumnGap {
  id: string;
  field: ColumnField;
  column: string;
  /** Whether "not in this file" is a possible answer. */
  optional: boolean;
}

export function findColumnGaps(
  columns: Record<string, unknown>,
  detected: DetectedColumn[],
  { byIndex, amountMode }: { byIndex: boolean; amountMode: AmountMode },
): ColumnGap[] {
  // Nothing was read at all: that is a problem with the file, not with its columns.
  if (detected.length === 0) return [];
  const fields = Object.keys(FIELD_WORDS) as ColumnField[];
  return fields.flatMap((field) => {
    const value = columns[field];
    if (value === undefined || value === null) return [];
    if (!usesField(field, amountMode)) return [];
    return (Array.isArray(value) ? value : [value])
      .map(String)
      .filter((ref) => ref !== "" && !hasColumn(ref, detected, byIndex))
      .map((ref) => ({
        id: field === "description" ? `${field}:${ref}` : field,
        field,
        column: ref,
        optional: !REQUIRED_FIELDS.includes(field),
      }));
  });
}

export function gapMessage(
  gap: ColumnGap,
  { used, byIndex }: { used: boolean; byIndex: boolean },
): string {
  const column =
    byIndex && /^\d+$/.test(gap.column)
      ? `column ${Number(gap.column) + 1}`
      : `column “${gap.column}”`;
  const link = used ? " that you used for " : ", which was picked for ";
  return `This file has no ${column}${link}${FIELD_WORDS[gap.field]}.`;
}

/** What giving up a column costs, where that is not obvious. */
export function gapConsequence(
  field: ColumnField,
  currency: string,
): string | undefined {
  if (field === "externalId") {
    return "Without it, payments you already imported can be offered again.";
  }
  if (field === "currency") {
    return `Without it, every payment is read as ${currency}.`;
  }
  if (field === "balance") {
    return "Without it, Kept cannot check the balance.";
  }
  if (field === "originalAmount" || field === "originalCurrency") {
    return "Without it, the original amount and currency are both left out.";
  }
  return undefined;
}

/**
 * The answer to a gap. `choice` is another column, or "" for "not in this file";
 * `previous` is the earlier answer, when the user changes it.
 */
export function answerGap(
  choices: Choices,
  gap: ColumnGap,
  choice: string,
  previous: string = gap.column,
): Choices {
  if (gap.field !== "description") {
    return {
      columns: { ...choices.columns, [gap.field]: choice },
      description: [...choices.description],
    };
  }
  const at = previous === "" ? -1 : choices.description.indexOf(previous);
  const description = [...choices.description];
  if (at < 0) description.push(choice);
  else description[at] = choice;
  return {
    columns: { ...choices.columns },
    description: [...new Set(description)].filter((name) => name !== ""),
  };
}

/** Turns column names into positions, for a file whose first line is already a payment. */
export function toPositions(
  choices: Choices,
  detected: DetectedColumn[],
): Choices {
  const position = (ref: string) => {
    const column = detected.find((c) => normalize(c.name) === normalize(ref));
    return column ? String(column.index) : ref;
  };
  return {
    columns: Object.fromEntries(
      SINGLE_FIELDS.map((field) => {
        const ref = choices.columns[field];
        return [field, ref === "" ? "" : position(ref)];
      }),
    ) as Choices["columns"],
    description: choices.description.map(position),
  };
}

const DATE_OR_NUMBER =
  /^(\d{1,4}[./-]\d{1,2}[./-]\d{1,4}|\d{8}|[-+]?\d[\d' .,]*)$/;

/** A line of column names holds no dates and no numbers; a payment does. */
export const looksLikeData = (cells: string[]) =>
  cells.some((cell) => DATE_OR_NUMBER.test(cell.trim()));

const DATE_SHAPES: Record<DateFormat, RegExp> = {
  "YYYY-MM-DD": /^\d{4}-\d{2}-\d{2}/,
  "DD.MM.YYYY": /^\d{1,2}\.\d{1,2}\.\d{4}/,
  "DD/MM/YYYY": /^\d{1,2}\/\d{1,2}\/\d{4}/,
  "MM/DD/YYYY": /^\d{1,2}\/\d{1,2}\/\d{4}/,
  "DD.MM.YY": /^\d{1,2}\.\d{1,2}\.\d{2}$/,
  YYYYMMDD: /^\d{8}$/,
};

/** The date format a sample is written in; `current` when that already fits. */
export function dateFormatFor(sample: string, current: DateFormat): DateFormat {
  if (DATE_SHAPES[current].test(sample)) return current;
  return DATE_FORMATS.find((f) => DATE_SHAPES[f].test(sample)) ?? current;
}

export function numberMarksFor<D extends string, T extends string>(
  samples: string[],
  current: { decimal: D; thousands: T },
): { decimal: D | "." | ","; thousands: T | "'" | "" } {
  const decimal = samples.some((v) => /,\d{1,2}$/.test(v))
    ? ","
    : samples.some((v) => /\.\d{1,2}$/.test(v))
      ? "."
      : current.decimal;
  const thousands = samples.some((v) => v.includes("'"))
    ? "'"
    : current.thousands === (decimal as string)
      ? ""
      : current.thousands;
  return { decimal, thousands };
}
