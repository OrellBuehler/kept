import { describe, expect, it } from "vitest";
import { categoriesForRow, checkSplit, type SplitRow } from "./split-editor";

const row = (categoryId = "", amount = "", note = ""): SplitRow => ({
  categoryId,
  amount,
  note,
});
const payment = { amount: -12000, categoryId: "food" };

describe("checkSplit", () => {
  it("leaves the rest to the payment's own category", () => {
    const out = checkSplit(
      payment,
      [row("home", "35"), row("health", "0,05")],
      "CHF",
    );
    expect(out.rest).toBe(8495);
    expect(out.filled).toBe(2);
    expect(out.rows).toEqual([{}, {}]);
  });

  it("works on income", () => {
    expect(
      checkSplit({ amount: 500, categoryId: null }, [row("a", "1.50")], "CHF")
        .rest,
    ).toBe(350);
  });

  it("goes to zero or below when the parts use everything up", () => {
    expect(checkSplit(payment, [row("home", "120")], "CHF").rest).toBe(0);
    expect(checkSplit(payment, [row("home", "1'000.00")], "CHF").rest).toBe(
      -88000,
    );
  });

  it("ignores blank rows", () => {
    const out = checkSplit(payment, [row(), row("home", "10")], "CHF");
    expect(out.filled).toBe(1);
    expect(out.rows[0]).toEqual({});
    expect(out.rest).toBe(11000);
  });

  it("names what is wrong with each row and leaves bad amounts out", () => {
    const out = checkSplit(
      payment,
      [
        row("", "10"),
        row("home", "-5"),
        row("home", "1.234"),
        row("food", "abc"),
        row("health", ""),
      ],
      "CHF",
    );
    expect(out.rows).toEqual([
      { category: "Choose a category." },
      { amount: "Enter an amount above zero." },
      {
        category: "Choose another category.",
        amount: "Amount has too many decimal places or is too large.",
      },
      {
        category: "Choose another category.",
        amount: "Enter a valid amount, e.g. 12.50.",
      },
      { amount: "Enter a valid amount, e.g. 12.50." },
    ]);
    expect(out.rest).toBe(11000);
  });

  it("follows the currency's decimals", () => {
    const yen = { amount: -1000, categoryId: null };
    expect(checkSplit(yen, [row("a", "300")], "JPY").rest).toBe(700);
    expect(checkSplit(yen, [row("a", "3.5")], "JPY").rows[0]?.amount).toBe(
      "Amount has too many decimal places or is too large.",
    );
  });
});

describe("categoriesForRow", () => {
  const all = ["food", "home", "health"].map((id) => ({ id }));

  it("leaves out the main category and what other rows took", () => {
    const rows = [row("home"), row()];
    expect(categoriesForRow(all, "food", rows, 1)).toEqual([{ id: "health" }]);
    expect(categoriesForRow(all, "food", rows, 0)).toEqual([
      { id: "home" },
      { id: "health" },
    ]);
  });

  it("keeps a row's choice after it became the main category", () => {
    expect(categoriesForRow(all, "home", [row("home")], 0)).toContainEqual({
      id: "home",
    });
  });
});
