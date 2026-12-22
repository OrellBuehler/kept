import { describe, expect, it } from "vitest";
import { parseTabular, previewTabular } from "$lib/server/importers/csv";
import {
  parseMappingProfile,
  type CsvMappingProfileInput,
} from "$lib/server/importers/mapping";
import { readCsv, readXlsx } from "$lib/server/importers/tabular";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { fixture } from "$lib/testing/fixtures";
import { buildXlsx } from "$lib/testing/fixtures/xlsx/build";
import { SIMPLE_CSV_PROFILE, uploadFixture } from "$lib/testing/imports";
import { seedAccount } from "$lib/testing/ledger";
import { useTestStore } from "$lib/testing/store";
import { guessProfile, mappingContext } from "./mapping-context";
import { saveCsvProfile } from "./profiles";

useTestDB();
useTestStore();

const columnsOf = (draft: CsvMappingProfileInput) =>
  draft.columns as Record<string, unknown>;

const amountColumnsOf = (draft: CsvMappingProfileInput) => {
  const { amount, credit, debit, indicator } = columnsOf(draft);
  return { amount, credit, debit, indicator };
};

const read = (path: string) => readCsv(fixture(path));

/** Imports the rows with nothing but the guess, as a user would who confirms it. */
const amountsOf = (rows: string[][], draft = guessProfile(rows, "CHF")) =>
  parseTabular(rows, parseMappingProfile(draft)).transactions.map(
    (t) => t.amount,
  );

/** Header plus one row per line, semicolon separated, to keep tables readable. */
const table = (...lines: string[]) => lines.map((line) => line.split(";"));

describe("guessProfile", () => {
  it("never uses the date or amount columns as description", () => {
    const rows = [
      ["Buchungsdatum", "Valuta", "Buchungstext", "Betrag", "Waehrung"],
      ["01.03.2024", "01.03.2024", "Miete Maerz", "-1'850,00", "CHF"],
      ["05.03.2024", "05.03.2024", "Gehalt", "12'345,60", "CHF"],
    ];
    const c = guessProfile(rows, "CHF").columns as Record<string, unknown>;
    expect(c.bookingDate).toBe("Buchungsdatum");
    expect(c.amount).toBe("Betrag");
    expect(c.description).toBe("Buchungstext");
  });

  it("leaves description unset when only date and amount columns match", () => {
    const rows = [
      ["Buchungsdatum", "Betrag"],
      ["01.03.2024", "-10,00"],
    ];
    const c = guessProfile(rows, "CHF").columns as Record<string, unknown>;
    expect(c.description).toBeUndefined();
  });

  const cardRows = [
    ["Transaction date", "Description", "Merchant", "Currency", "Amount"],
    ["31.12.2025", "SAMPLE CAFE, EXAMPLETOWN", "Sample Cafe", "CHF", "14.60"],
    ["30.12.2025", "DEMO SHOP ONLINE", "Demo Shop", "CHF", "143.40"],
    ["28.12.2025", "YOUR PAYMENT - THANK YOU", "", "CHF", "-500.00"],
    ["27.12.2025", "EXAMPLE GROCER", "Example Grocer", "CHF", "1.95"],
  ];

  it("inverts the sign for a credit card file that lists purchases as positive", () => {
    expect(guessProfile(cardRows, "CHF", "credit_card").invertSign).toBe(true);
  });

  it("keeps the sign for other accounts and for card files with negative purchases", () => {
    expect(guessProfile(cardRows, "CHF", "current").invertSign).toBeUndefined();
    const negative = cardRows.map((row, i) =>
      i === 0
        ? row
        : row.map((cell, j) =>
            j === 4
              ? cell.startsWith("-")
                ? cell.slice(1)
                : `-${cell}`
              : cell,
          ),
    );
    expect(
      guessProfile(negative, "CHF", "credit_card").invertSign,
    ).toBeUndefined();
  });

  it("picks the currency and counterparty columns by name", () => {
    const c = guessProfile(cardRows, "CHF").columns as Record<string, unknown>;
    expect(c.currency).toBe("Currency");
    expect(c.counterpartyName).toBe("Merchant");
    expect(c.description).toBe("Description");
  });
});

const PAID = [300000, -2020, -8000, 1200];

describe("guessProfile: money out and money in in two columns", () => {
  const unused = { amount: undefined, indicator: undefined };

  it.each([
    ["csv/split-balance-de.csv", "Belastung", "Gutschrift", PAID],
    ["csv/split-balance-fr.csv", "Débit", "Crédit", PAID],
    ["csv/split-balance-it.csv", "Addebiti", "Accrediti", [...PAID].reverse()],
    ["csv/split-balance-en.csv", "Paid out", "Paid in", PAID],
    [
      "csv/split-columns.csv",
      "Debit",
      "Credit",
      [300000, -780, -6000, 2500, 0],
    ],
  ])("preselects both columns of %s", (path, debit, credit, amounts) => {
    const rows = read(path);
    for (const type of ["current", "credit_card"] as const) {
      const draft = guessProfile(rows, "CHF", type);
      expect(draft.amountMode).toBe("split");
      expect(draft.invertSign).toBeUndefined();
      expect(amountColumnsOf(draft)).toEqual({ ...unused, debit, credit });
      expect(amountsOf(rows, draft)).toEqual(amounts);
    }
  });

  it.each([
    ["Belastung", "Gutschrift"],
    ["Lastschrift", "Gutschrift"],
    ["Soll", "Haben"],
    ["Belastung CHF", "Gutschrift CHF"],
    ["Belastungsbetrag", "Gutschriftsbetrag"],
    ["Ausgaben", "Einnahmen"],
    ["Débit", "Crédit"],
    ["Montant débit", "Montant crédit"],
    ["Retraits", "Versements"],
    ["Addebito", "Accredito"],
    ["Dare", "Avere"],
    ["Uscite", "Entrate"],
    ["Debit Amount", "Credit Amount"],
    ["Withdrawals", "Deposits"],
    ["Money Out", "Money In"],
    ["Out", "In"],
    ["DR", "CR"],
    ["Belastung Fr.", "Gutschrift Fr."],
    ["Amount debited", "Amount credited"],
    ["Zahlungsausgang", "Zahlungseingang"],
  ])("knows the pair %s / %s", (debit, credit) => {
    const rows = table(
      `Datum;Text;${credit};${debit}`,
      "01.03.2024;Gehalt;100.00;",
      "02.03.2024;Sample Cafe;;4.50",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("split");
    expect(amountColumnsOf(draft)).toEqual({ ...unused, debit, credit });
    expect(amountsOf(rows, draft)).toEqual([10000, -450]);
  });

  it("picks the pair even when one column is empty in this file", () => {
    const rows = table(
      "Datum;Text;Belastung;Gutschrift;Saldo",
      "01.03.2024;Sample Cafe;4.50;;95.50",
      "02.03.2024;Sample Shop;10.00;;85.50",
    );
    const draft = guessProfile(rows, "CHF");
    expect(amountColumnsOf(draft)).toEqual({
      ...unused,
      debit: "Belastung",
      credit: "Gutschrift",
    });
    expect(amountsOf(rows, draft)).toEqual([-450, -1000]);
  });

  it("prefers the pair over a detail amount that is mostly empty", () => {
    const rows = table(
      "Datum;Text;Betrag Detail;Valuta;Belastung CHF;Gutschrift CHF;Saldo CHF",
      "01.03.2024;Gehalt;;01.03.2024;;100.00;100.00",
      "02.03.2024;Sammelauftrag;4.50;02.03.2024;4.50;;95.50",
    );
    const draft = guessProfile(rows, "CHF");
    expect(amountColumnsOf(draft)).toEqual({
      ...unused,
      debit: "Belastung CHF",
      credit: "Gutschrift CHF",
    });
  });

  it("prefers the pair over an amount column without signs", () => {
    const rows = table(
      "Date;Amount;Debit;Credit",
      "2024-03-01;100.00;;100.00",
      "2024-03-02;4.50;4.50;",
    );
    expect(amountsOf(rows)).toEqual([10000, -450]);
  });

  it("keeps a complete signed amount column next to the pair", () => {
    const rows = table(
      "Date;Amount;Debit;Credit",
      "2024-03-01;100.00;;100.00",
      "2024-03-02;-4.50;4.50;",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single");
    expect(columnsOf(draft).amount).toBe("Amount");
  });

  it("leaves the amount open when it and the pair say different things", () => {
    const rows = table(
      "Date;Amount;Debit;Credit",
      "2024-03-01;100.00;;6000",
      "2024-03-02;4.50;6500;",
    );
    expect(amountColumnsOf(guessProfile(rows, "CHF"))).toEqual({
      amount: undefined,
      indicator: undefined,
      credit: undefined,
      debit: undefined,
    });
  });

  it("keeps the amount column when the pair next to it is empty", () => {
    const rows = table(
      "Date;Amount;Debit;Credit",
      "2024-03-01;100.00;;",
      "2024-03-02;4.50;;",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single");
    expect(columnsOf(draft).amount).toBe("Amount");
  });

  it("does not take a lone column when another number is left unexplained", () => {
    const rows = table(
      "Datum;Text;Wert;Haben",
      "01.03.2024;Sample Cafe;-4.50;95.50",
      "02.03.2024;Sample Shop;-10.00;85.50",
    );
    expect(amountColumnsOf(guessProfile(rows, "CHF"))).toEqual({
      amount: undefined,
      indicator: undefined,
      credit: undefined,
      debit: undefined,
    });
  });

  it("takes a lone column next to a balance without a name", () => {
    const rows = table(
      "Datum;Text;Belastung;Neu",
      "01.03.2024;Sample Cafe;4.50;95.50",
      "02.03.2024;Sample Shop;10.00;85.50",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).debit).toBe("Belastung");
  });

  it("does not mistake booking accounts for money in and out", () => {
    const rows = table(
      "Datum;Text;Soll;Haben;Betrag",
      "01.03.2024;Gehalt;1020;6000;100.00",
      "02.03.2024;Miete;6500;1020;-4.50",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single");
    expect(columnsOf(draft).amount).toBe("Betrag");
  });

  it("uses a lone debit column as money out", () => {
    const rows = table(
      "Datum;Text;Belastung;Saldo",
      "01.03.2024;Sample Cafe;4.50;95.50",
      "02.03.2024;Sample Shop;10.00;85.50",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("split");
    expect(amountColumnsOf(draft)).toEqual({
      ...unused,
      debit: "Belastung",
      credit: undefined,
    });
    expect(amountsOf(rows, draft)).toEqual([-450, -1000]);
  });

  it.each([
    [
      "the partner has an unknown name",
      table(
        "Datum;Text;Belastung;Zugang;Lauf",
        "01.03.2024;Gehalt;;100.00;100.00",
        "02.03.2024;Sample Cafe;4.50;;95.50",
      ),
    ],
    [
      "both columns are filled in one row",
      table(
        "Datum;Text;Debit;Credit",
        "01.03.2024;Gehalt;5.00;100.00",
        "02.03.2024;Sample Cafe;4.50;",
      ),
    ],
    [
      "money in holds negative values",
      table(
        "Datum;Text;Debit;Credit",
        "01.03.2024;Storno;;-100.00",
        "02.03.2024;Sample Cafe;4.50;",
      ),
    ],
    [
      "two columns claim to be money out",
      table(
        "Datum;Text;Debit;Belastung;Credit",
        "01.03.2024;Gehalt;;;100.00",
        "02.03.2024;Sample Cafe;4.50;4.00;",
      ),
    ],
  ])("leaves the amount open when %s", (_, rows) => {
    const draft = guessProfile(rows, "CHF");
    expect(amountColumnsOf(draft)).toEqual({
      ...unused,
      credit: undefined,
      debit: undefined,
    });
  });

  it("works for Excel files", () => {
    const rows = readXlsx(
      buildXlsx([
        {
          name: "Statement",
          rows: [
            ["Date", "Text", "Debit", "Credit", "Balance"],
            [{ date: "2024-03-02" }, "Salary", null, 3000, 3012.4],
            [{ date: "2024-03-05" }, "Sample Cafe", 20.2, null, 2992.2],
          ],
        },
      ]),
      { decimalSeparator: "." },
    );
    expect(amountsOf(rows)).toEqual([300000, -2020]);
  });
});

describe("guessProfile: running balance", () => {
  it.each([
    "Saldo",
    "Saldo CHF",
    "Kontostand",
    "Tagessaldo",
    "Sld.",
    "Balance",
    "Running Bal.",
    "Available balance",
    "Solde",
    "Solde disponible",
    "Saldo contabile",
    "Saldo disponibile",
    "Importo saldo",
    "Montant du solde",
    "Balance Amount",
  ])("never takes %s as the amount", (name) => {
    const alone = table(`Datum;Text;${name}`, "01.03.2024;Sample Cafe;95.50");
    expect(columnsOf(guessProfile(alone, "CHF")).amount).toBeUndefined();

    const first = table(
      `Datum;Text;${name};Wert`,
      "01.03.2024;Sample Cafe;95.50;-4.50",
    );
    expect(columnsOf(guessProfile(first, "CHF")).amount).toBe("Wert");
  });

  it("recognizes a balance by how it moves when no header says so", () => {
    const rows = read("csv/balance-unnamed.csv");
    const draft = guessProfile(rows, "CHF");
    expect(columnsOf(draft).amount).toBe("Column B");
    expect(amountsOf(rows, draft)).toEqual(PAID);
  });

  it("does so for a file with the newest payment first", () => {
    const [header, ...body] = read("csv/balance-unnamed.csv");
    const rows = [header!, ...body.reverse()];
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBe("Column B");
  });

  it("does so when the balance is only shown once a day", () => {
    const rows = table(
      "Date;Text;X;Y",
      "2024-03-01;Gehalt;;100.00",
      "2024-03-01;Sample Cafe;95.50;-4.50",
      "2024-03-02;Sample Shop;;-10.00",
      "2024-03-02;Demo Services;80.50;-5.00",
      "2024-03-03;Sample Cafe;76.00;-4.50",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBe("Y");
  });

  it.each([
    [
      "two number columns could both be it",
      table(
        "Date;Text;X;Y",
        "2024-03-01;Sample Cafe;4.50;17.00",
        "2024-03-02;Sample Shop;10.00;3.20",
      ),
    ],
    [
      "one payment cannot show which is the balance",
      table("Date;Text;X;Y", "2024-03-01;Sample Cafe;95.50;-4.50"),
    ],
    [
      "money out and money in have names Kept does not know",
      table(
        "Date;Text;X;Y;Z",
        "2024-03-01;Gehalt;;100.00;100.00",
        "2024-03-02;Sample Cafe;4.50;;95.50",
        "2024-03-03;Sample Shop;10.00;;85.50",
      ),
    ],
    [
      "the other column holds amounts with a currency in the cell",
      table(
        "Date;Text;X;Y",
        "2024-03-01;Sample Cafe;CHF 4.50;95.50",
        "2024-03-02;Sample Shop;CHF 10.00;85.50",
      ),
    ],
    [
      "the only number column has gaps",
      table("Date;Text;X", "2024-03-01;Gehalt;", "2024-03-02;Sample Cafe;4.50"),
    ],
  ])("leaves the amount open when %s", (_, rows) => {
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single");
    expect(columnsOf(draft).amount).toBeUndefined();
  });

  it("asks when an empty column could be the other half of the amount", () => {
    const rows = table(
      "Date;Text;X;Y",
      "2024-03-01;Sample Cafe;4.50;",
      "2024-03-02;Sample Shop;10.00;",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBeUndefined();
  });

  it("is not put off by an empty column when the amounts carry signs", () => {
    const rows = table(
      "Date;Text;X;Note",
      "2024-03-01;Sample Cafe;-4.50;",
      "2024-03-02;Sample Shop;-10.00;",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBe("X");
  });

  it("still reads the number format when the amount is left open", () => {
    const rows = table(
      "Datum;Text;X;Y",
      "01.03.2024;Sample Cafe;1'004,50;17,00",
      "02.03.2024;Sample Shop;10,00;3,20",
    );
    expect(guessProfile(rows, "CHF")).toMatchObject({
      decimalSeparator: ",",
      thousandsSeparator: "'",
    });
  });

  it("never takes a second date column or a row number as the amount", () => {
    const rows = table(
      "Datum;Valuta;Nr;Wert",
      "01.03.2024;01.03.2024;1;-4.50",
      "02.03.2024;02.03.2024;2;-10.00",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBe("Wert");
  });

  it("does not rule out a column of money for a word in its name", () => {
    const rows = table(
      "Date;Text;Bewegung Konto;Neu",
      "2024-03-01;Sample Cafe;-4.50;95.50",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBeUndefined();
  });

  it("sees a balance that runs on a column it would not pick itself", () => {
    const rows = table(
      "Date;Tax payment;Neu",
      "2024-03-01;-4.50;95.50",
      "2024-03-02;-10.00;85.50",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBeUndefined();
  });

  it("reads number marks from every row, not only the first ones", () => {
    const rows = table(
      "Datum;Betrag",
      "01.03.2024;-4",
      "02.03.2024;-5",
      "03.03.2024;-6",
      "04.03.2024;-1.850,00",
    );
    expect(amountsOf(rows)).toEqual([-400, -500, -600, -185000]);
  });

  it("skips the original amount of a foreign payment", () => {
    const rows = table(
      "Date;Original Amount;Original Currency;Amount",
      "2024-03-01;100.00;USD;92.15",
    );
    expect(columnsOf(guessProfile(rows, "CHF")).amount).toBe("Amount");
  });
});

describe("guessProfile: a column that says money in or out", () => {
  it.each([
    ["csv/indicator.csv", "Type", [250000, -1990, -500, 0]],
    ["csv/marker-balance-de.csv", "S/H", PAID],
  ])("uses the marker of %s", (path, indicator, amounts) => {
    const rows = read(path);
    for (const type of ["current", "credit_card"] as const) {
      const draft = guessProfile(rows, "CHF", type);
      expect(draft.amountMode).toBe("single_with_indicator");
      expect(draft.invertSign).toBeUndefined();
      expect(columnsOf(draft).indicator).toBe(indicator);
      expect(amountsOf(rows, draft)).toEqual(amounts);
    }
  });

  it.each([
    ["Soll", "Haben"],
    ["Belastung", "Gutschrift"],
    ["Débit", "Crédit"],
    ["Addebito", "Accredito"],
    ["Debit", "Credit"],
    ["OUT", "IN"],
  ])("reads the words %s and %s", (debit, credit) => {
    const rows = table(
      "Date;Betrag;Art",
      `2024-03-01;100.00;${credit}`,
      `2024-03-02;4.50;${debit}`,
    );
    expect(amountsOf(rows)).toEqual([10000, -450]);
  });

  it("knows the other word when a file only shows one direction", () => {
    const rows = table("Date;Betrag;S/H", "2024-03-01;4.50;S");
    const draft = guessProfile(rows, "CHF");
    expect(draft.indicatorDebitValues).toContain("S");
    expect(draft.indicatorCreditValues).toContain("H");
    expect(amountsOf(rows, draft)).toEqual([-450]);
  });

  it("keeps the signed amount when the marker only repeats the sign", () => {
    const rows = table(
      "Date;Amount;Type",
      "2024-03-01;100.00;Credit",
      "2024-03-02;-4.50;Debit",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single");
    expect(columnsOf(draft).indicator).toBeUndefined();
  });

  it.each(["Sens", "Segno", "Richtung"])(
    "trusts a column named %s that only shows one direction",
    (name) => {
      const rows = table(`Date;Betrag;${name}`, "2024-03-01;4.50;D");
      expect(amountsOf(rows)).toEqual([-450]);
    },
  );

  it("asks for the words when it does not know them", () => {
    const rows = table(
      "Datum;Betrag;Soll/Haben",
      "01.03.2024;100.00;X",
      "02.03.2024;4.50;Y",
    );
    const draft = guessProfile(rows, "CHF");
    expect(draft.amountMode).toBe("single_with_indicator");
    expect(columnsOf(draft).indicator).toBe("Soll/Haben");
    const preview = previewTabular(rows, parseMappingProfile(draft));
    expect(preview.every((r) => r.error && !r.transaction)).toBe(true);
  });

  it("ignores a status column that happens to use one letter", () => {
    const rows = table(
      "Date;Amount;Status",
      "2024-03-01;4.50;D",
      "2024-03-02;5.00;D",
    );
    expect(guessProfile(rows, "CHF").amountMode).toBe("single");
  });
});

describe("guessProfile: files it already read correctly", () => {
  const plain = { bookingDate: "Date", amount: "Amount", description: "Text" };
  const full = {
    bookingDate: "Date",
    amount: "Amount",
    description: "Description",
    currency: "Currency",
    counterpartyName: "Counterparty",
  };
  const german = {
    bookingDate: "Datum",
    amount: "Betrag",
    description: "Text",
  };

  it.each([
    ["ascending-balance", plain],
    ["bad-rows", plain],
    ["bank-reference", plain],
    [
      "comma-dot",
      { ...full, bookingDate: "Booking Date", description: "Description" },
    ],
    [
      "credit-card-inverted",
      {
        bookingDate: "Transaction Date",
        amount: "Amount",
        currency: "Currency",
        counterpartyName: "Merchant",
      },
    ],
    ["descending-balance", plain],
    ["empty-statement", { ...plain, bookingDate: "" }],
    ["mixed-currencies", { ...plain, currency: "Currency" }],
    ["overlap-a", full],
    ["overlap-b", full],
    ["preamble-footer", { bookingDate: "" }],
    [
      "quoted-fields",
      {
        bookingDate: "Date",
        amount: "Amount",
        description: "Description",
        counterpartyName: "Counterparty",
      },
    ],
    [
      "semicolon-comma-thousands",
      {
        ...german,
        bookingDate: "Buchungsdatum",
        currency: "Waehrung",
      },
    ],
    ["utf16le-bom", plain],
    ["utf8-bom", { ...plain, currency: "Currency" }],
    ["windows-1252-umlauts", german],
  ])("guesses %s as before", (name, columns) => {
    const draft = guessProfile(read(`csv/${name}.csv`), "CHF");
    expect(draft.amountMode).toBe("single");
    expect(draft.columns).toEqual(columns);
  });

  it("guesses the Excel fixture as before", () => {
    const rows = readXlsx(fixture("xlsx/statement.xlsx"), {
      decimalSeparator: ".",
    });
    expect(guessProfile(rows, "CHF").columns).toEqual(full);
  });
});

describe("mappingContext: error texts", () => {
  const FIELD_PATHS =
    /columns\.|bookingDate|amountMode|headerRow|defaultCurrency|originalAmount|counterpartyIban/;

  async function upload(path: string) {
    const user = await createTestUser();
    const account = await seedAccount(user.id);
    const id = await uploadFixture(user.id, account.id, path);
    return { user, account, id };
  }

  it("names a column the saved setup expects in plain words", async () => {
    const { user, account, id } = await upload("csv/split-balance-de.csv");
    await saveCsvProfile(user.id, account.id, "Mine", SIMPLE_CSV_PROFILE);
    const { errors } = await mappingContext(user.id, id);
    expect(errors).toHaveLength(1);
    expect(errors[0]).toMatch(/^Column "Date" for the date was not found/);
    expect(errors[0]).not.toMatch(FIELD_PATHS);
  });

  it.each([
    ["nothing chosen", { amountMode: "single", columns: {} }],
    ["no columns at all", { amountMode: "split" }],
    [
      "no marker column",
      {
        amountMode: "single_with_indicator",
        columns: { bookingDate: "Date" },
      },
    ],
    [
      "half of the original amount",
      {
        ...SIMPLE_CSV_PROFILE,
        columns: {
          ...SIMPLE_CSV_PROFILE.columns,
          originalAmount: "Amount",
        },
      },
    ],
    [
      "no currency",
      {
        ...SIMPLE_CSV_PROFILE,
        columns: { bookingDate: "Date", amount: "Amount" },
      },
    ],
    ["names without a line of names", { ...SIMPLE_CSV_PROFILE, headerRow: 0 }],
  ])("has no field paths for %s", async (_, draft) => {
    const { user, id } = await upload("csv/overlap-a.csv");
    const { errors, profile } = await mappingContext(user.id, id, draft);
    expect(profile).toBeNull();
    expect(errors.length).toBeGreaterThan(0);
    for (const message of errors) expect(message).not.toMatch(FIELD_PATHS);
  });
});
