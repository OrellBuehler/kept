import { describe, expect, it } from "vitest";
import { guessProfile } from "./mapping-context";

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
