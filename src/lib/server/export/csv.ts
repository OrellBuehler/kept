import { currencyExponent, toDecimalString, type Minor } from "$lib/money";
import type { AppLocale } from "$lib/preferences";

/** A plain decimal with "."; kept apart from text so that it is never escaped or quoted. */
export interface CsvNumber {
  number: string;
}

export type CsvCell = string | CsvNumber | null;

export const csvAmount = (value: Minor, currency: string): CsvNumber => ({
  number: toDecimalString(value, currencyExponent(currency)),
});

/** What a spreadsheet set up for this number format splits columns on. */
const DELIMITERS: Record<AppLocale, "," | ";"> = {
  "en-GB": ",",
  "en-US": ",",
  "de-CH": ";",
  "de-DE": ";",
  "fr-CH": ";",
};

/** A first character that makes a spreadsheet read a cell as a formula. */
const FORMULA = /^[=+\-@\t\r]/;

function textCell(value: string): string {
  const safe = FORMULA.test(value) ? `'${value}` : value;
  return `"${safe.replaceAll('"', '""')}"`;
}

/** A CSV file as spreadsheets open it: UTF-8 with BOM, CRLF, one header row. */
export function toCsv(
  header: readonly string[],
  rows: readonly (readonly CsvCell[])[],
  locale: AppLocale,
): string {
  const mark = new Intl.NumberFormat(locale)
    .formatToParts(1.5)
    .find((part) => part.type === "decimal")!.value;
  const line = (cells: readonly CsvCell[]) =>
    cells
      .map((cell) => {
        if (cell === null) return "";
        if (typeof cell === "string") return textCell(cell);
        return cell.number.replace(".", mark);
      })
      .join(DELIMITERS[locale]);
  return `\uFEFF${[header, ...rows].map(line).join("\r\n")}\r\n`;
}
