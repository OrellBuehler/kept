import { eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { allocate } from "$lib/server/bills/allocations";
import { bills, getDB } from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { SEARCH_BILL_LIMIT, searchIndex } from "./device-index";

useTestDB();

const TODAY = "2026-10-01";

async function setup() {
  const user = await createTestUser();
  const account = await seedAccount(user.id);
  const pay = (
    counterpartyName: string | null,
    bookingDate: string,
    cents = 1000,
  ) =>
    seedImportedTransaction(user.id, account.id, {
      counterpartyName,
      bookingDate,
      amount: minor(-cents),
    });
  return { user, pay };
}

describe("searchIndex payees", () => {
  it("merges case and blanks, names them as last written, most recent first", async () => {
    const { user, pay } = await setup();
    await pay("MÜSTER SHOP", "2026-01-05");
    await pay("  Müster Shop ", "2026-03-03");
    await pay("Beispiel AG", "2026-03-03");
    await pay("Example Store", "2026-09-30");
    await pay("   ", "2026-09-01");
    await pay(null, "2026-09-01");

    const { payees } = await searchIndex(user.id, { today: TODAY });

    expect(payees).toEqual([
      { name: "Example Store", count: 1, lastDate: "2026-09-30" },
      { name: "Beispiel AG", count: 1, lastDate: "2026-03-03" },
      { name: "Müster Shop", count: 2, lastDate: "2026-03-03" },
    ]);
  });

  it("leaves out payments older than 24 months", async () => {
    const { user, pay } = await setup();
    await pay("Old Shop", "2024-09-30");
    await pay("Kept Shop", "2024-10-01");

    const { payees } = await searchIndex(user.id, { today: TODAY });

    expect(payees.map((p) => p.name)).toEqual(["Kept Shop"]);
  });
});

describe("searchIndex bills", () => {
  it("says what is settled, leaves out cancelled bills and amounts", async () => {
    const { user, pay } = await setup();
    const open = await seedBill(user.id, { creditorName: "Open AG" });
    const part = await seedBill(user.id, { creditorName: "Part AG" });
    const paid = await seedBill(user.id, { creditorName: "Paid AG" });
    const gone = await seedBill(user.id, { creditorName: "Gone AG" });
    await getDB()
      .update(bills)
      .set({ cancelled: true })
      .where(eq(bills.id, gone.id));
    const some = await pay("Part AG", "2026-09-01", 1);
    await allocate(user.id, part.id, some.id, minor(1), "user");
    const all = await pay("Paid AG", "2026-09-02", paid.amount!);
    await allocate(user.id, paid.id, all.id, paid.amount!, "user");

    const result = await searchIndex(user.id, { today: TODAY });

    const settled = Object.fromEntries(
      result.bills.map((b) => [b.id, b.settled]),
    );
    expect(settled).toEqual({
      [open.id]: false,
      [part.id]: false,
      [paid.id]: true,
    });
    expect(Object.keys(result.bills[0]!).sort()).toEqual([
      "creditorName",
      "dueDate",
      "id",
      "invoiceNumber",
      "settled",
    ]);
  });

  it("caps the list", async () => {
    const { user } = await setup();
    for (let i = 0; i <= SEARCH_BILL_LIMIT; i++) await seedBill(user.id);

    const result = await searchIndex(user.id, { today: TODAY });

    expect(result.bills).toHaveLength(SEARCH_BILL_LIMIT);
  });
});

describe("searchIndex scoping", () => {
  it("answers only what belongs to the user", async () => {
    const mine = await setup();
    const other = await setup();
    await other.pay("Foreign Shop", "2026-09-01");
    await seedBill(other.user.id, { creditorName: "Foreign AG" });

    await expect(searchIndex(mine.user.id, { today: TODAY })).resolves.toEqual({
      payees: [],
      bills: [],
    });
  });
});
