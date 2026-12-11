import { minor, parseAmount } from "../../src/lib/money";
import {
  REVIEW_EMPLOYER_IBAN,
  REVIEW_STATEMENT_IBAN,
} from "../../src/lib/testing/fixtures/review-files";
import { buildCamt053, type Statement } from "../seed-demo/camt";
import { addDays, plain, type Entry } from "../seed-demo/ledger";

export const STATEMENT_CURRENCY = "CHF";
const OPENING = "4218.60";

interface Row {
  daysAgo: number;
  counterparty: string;
  description: string;
  amount: string;
  iban?: string;
}

// Every day number is distinct, so no two rows look alike to the importer.
const ROWS: Row[] = [
  {
    daysAgo: 28,
    counterparty: "Example Landlord AG",
    description: "Rent",
    amount: "-1650.00",
  },
  {
    daysAgo: 26,
    counterparty: "Example Employer AG",
    description: "Salary",
    amount: "5400.00",
    iban: REVIEW_EMPLOYER_IBAN,
  },
  {
    daysAgo: 25,
    counterparty: "Sample Grocers",
    description: "Card payment groceries",
    amount: "-87.45",
  },
  {
    daysAgo: 23,
    counterparty: "Example Telecom AG",
    description: "Mobile subscription",
    amount: "-39.90",
  },
  {
    daysAgo: 21,
    counterparty: "Sample Cafe",
    description: "Card payment",
    amount: "-12.60",
  },
  {
    daysAgo: 19,
    counterparty: "Example Insurance AG",
    description: "Health insurance premium",
    amount: "-318.20",
  },
  {
    daysAgo: 17,
    counterparty: "Sample Grocers",
    description: "Card payment groceries",
    amount: "-64.10",
  },
  {
    daysAgo: 14,
    counterparty: "Example Transit",
    description: "Monthly travel pass",
    amount: "-85.00",
  },
  {
    daysAgo: 12,
    counterparty: "Erika Muster",
    description: "Refund shared dinner",
    amount: "45.00",
  },
  {
    daysAgo: 9,
    counterparty: "Sample Pharmacy",
    description: "Card payment",
    amount: "-23.75",
  },
  {
    daysAgo: 6,
    counterparty: "Sample Grocers",
    description: "Card payment groceries",
    amount: "-102.30",
  },
  {
    daysAgo: 4,
    counterparty: "Sample Cinema",
    description: "Tickets",
    amount: "-28.00",
  },
  {
    daysAgo: 2,
    counterparty: "Example Bookshop",
    description: "Online order",
    amount: "-34.90",
  },
];

/** The sample statement: thirteen bookings in the 30 days before `today`, newest last. */
export function reviewStatement(today: string): Statement {
  const entries: Entry[] = ROWS.map((row, i) => ({
    id: `REVIEW-${today.replaceAll("-", "")}-${String(i + 1).padStart(3, "0")}`,
    date: addDays(today, -row.daysAgo),
    amount: parseAmount(row.amount),
    counterparty: row.counterparty,
    counterpartyIban: row.iban ?? null,
    description: row.description,
    reference: null,
  })).sort((a, b) => a.date.localeCompare(b.date) || a.id.localeCompare(b.id));
  const from = addDays(today, -30);
  const opening = parseAmount(OPENING);
  const closing = minor(
    entries.reduce((total, e) => total + e.amount, opening),
  );
  return {
    id: `review-${today}`,
    iban: REVIEW_STATEMENT_IBAN,
    currency: STATEMENT_CURRENCY,
    from,
    to: today,
    opening: { amount: opening, date: from },
    closing: { amount: closing, date: today },
    entries,
  };
}

export const buildStatementXml = (today: string): string =>
  buildCamt053(reviewStatement(today));

const dotted = (date: string) => date.split("-").reverse().join(".");

const field = (value: string) =>
  /[;"\n]/.test(value) ? `"${value.replaceAll('"', '""')}"` : value;

/** The same bookings as a semicolon CSV with dd.mm.yyyy dates, split debit/credit columns and a running balance, newest first. */
export function buildStatementCsv(today: string): string {
  const statement = reviewStatement(today);
  let balance: number = statement.opening.amount;
  const rows = statement.entries.map((entry) => {
    balance += entry.amount;
    const debit = entry.amount < 0 ? plain(-entry.amount) : "";
    const credit = entry.amount > 0 ? plain(entry.amount) : "";
    return [
      dotted(entry.date),
      dotted(entry.date),
      `${entry.counterparty} - ${entry.description}`,
      debit,
      credit,
      plain(balance),
      STATEMENT_CURRENCY,
    ]
      .map(field)
      .join(";");
  });
  const header = "Booking date;Value date;Text;Debit;Credit;Balance;Currency";
  return `${[header, ...rows.reverse()].join("\r\n")}\r\n`;
}
