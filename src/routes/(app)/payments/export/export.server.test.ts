import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { formatReference } from "$lib/references";
import { createCategory } from "$lib/server/categories";
import { updatePreferences } from "$lib/server/preferences";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { EXAMPLE_IBAN as IBAN } from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { makeQrr } from "$lib/testing/pillar3a";
import { load } from "../+page.server";
import { GET } from "./+server";

type User = Awaited<ReturnType<typeof createTestUser>>;

async function download(user: User, query = "") {
  const r = await outcome(() =>
    GET(
      createTestEvent({
        user,
        url: `http://localhost/payments/export${query}`,
      }) as never,
    ),
  );
  expect(r.type).toBe("return");
  const response = (r as { value: Response }).value;
  const bytes = new Uint8Array(await response.arrayBuffer());
  const text = new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes);
  return { response, bytes, text, lines: text.slice(1).split("\r\n") };
}

async function world() {
  const u = await createTestUser();
  const other = await createTestUser();
  const main = await seedAccount(u.id, { name: "Daily" });
  const euro = await seedAccount(u.id, { name: "Holiday", currency: "EUR" });
  const food = await createCategory(u.id, {
    name: "Food",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });
  await seedImportedTransaction(u.id, main.id, {
    bookingDate: "2026-03-10",
    amount: minor(-194975),
    counterpartyName: '=HYPERLINK("x")',
    counterpartyIban: IBAN,
    description: "-50% deal; spring",
    reference: makeQrr(31),
    referenceType: "QRR",
    categoryId: food.id,
  });
  await seedImportedTransaction(u.id, euro.id, {
    bookingDate: "2026-03-09",
    amount: minor(2500),
    currency: "EUR",
    originalAmount: minor(2350),
    originalCurrency: "CHF",
    counterpartyName: "Example Payer",
  });
  const theirs = await seedAccount(other.id, { name: "Theirs" });
  await seedImportedTransaction(other.id, theirs.id, {
    counterpartyName: "Somebody Else",
  });
  return { u, other, main, euro, food, theirs };
}

describe("payments CSV export", () => {
  useTestDB();

  it("downloads the payments as a CSV attachment", async () => {
    const { u } = await world();
    const { response, bytes, lines } = await download(u);
    expect(response.headers.get("Content-Type")).toBe(
      "text/csv; charset=utf-8",
    );
    expect(response.headers.get("Content-Disposition")).toMatch(
      /^attachment; filename="kept-payments-\d{4}-\d{2}-\d{2}\.csv"$/,
    );
    expect(response.headers.get("Cache-Control")).toBe("private, no-store");
    expect([...bytes.slice(0, 3)]).toEqual([0xef, 0xbb, 0xbf]);
    expect(lines).toEqual([
      '"Date","Account","Payee","IBAN","Description","Reference","Category","Parts","Amount","Currency","Original amount","Original currency"',
      `"2026-03-10","Daily","'=HYPERLINK(""x"")","${IBAN}","'-50% deal; spring","${formatReference(makeQrr(31))}","Food",,-1949.75,"CHF",,`,
      '"2026-03-09","Holiday","Example Payer",,,,,,25.00,"EUR",23.50,"CHF"',
      "",
    ]);
  });

  it("follows the number format and ignores how IBANs are shown", async () => {
    const { u } = await world();
    await updatePreferences(u.id, { locale: "de-DE", ibanDisplay: "hidden" });
    const { text } = await download(u);
    expect(text).toContain(`"${IBAN}"`);
    expect(text).toContain(';-1949,75;"CHF";;\r\n');
  });

  it("applies the plain amount bounds", async () => {
    const { u } = await world();
    const { lines } = await download(u, "?atMost=-100");
    expect(lines).toHaveLength(3);
    expect(lines[1]).toContain('"Holiday"');
    expect((await download(u, "?atLeast=100")).lines[1]).toContain('"Daily"');
  });

  it("applies the page's filters and order", async () => {
    const { u, main, food } = await world();
    const payees = async (query: string) =>
      (await download(u, query)).lines.slice(1, -1).map((l) => l.split(",")[0]);
    expect(await payees(`?account=${main.id}`)).toEqual(['"2026-03-10"']);
    expect(await payees(`?category=${food.id}`)).toEqual(['"2026-03-10"']);
    expect(await payees("?uncategorized=true")).toEqual(['"2026-03-09"']);
    expect(await payees("?direction=in")).toEqual(['"2026-03-09"']);
    expect(await payees("?sort=date&order=asc")).toEqual([
      '"2026-03-09"',
      '"2026-03-10"',
    ]);
    expect(await payees("?q=nothing")).toEqual([]);
  });

  it("exports all pages, whatever page is open", async () => {
    const { u, main } = await world();
    await updatePreferences(u.id, { pageSize: 25 });
    for (let i = 0; i < 40; i++) {
      await seedImportedTransaction(u.id, main.id, {
        bookingDate: "2026-02-01",
        description: `row ${i}`,
      });
    }
    const page = await outcome(() =>
      load(
        createTestEvent({
          user: u,
          url: "http://localhost/payments?page=2",
        }) as never,
      ),
    );
    expect(
      (page as { value: { transactions: { items: unknown[] } } }).value
        .transactions.items,
    ).toHaveLength(17);
    const { lines } = await download(u, "?page=2&pageSize=5");
    expect(lines.slice(1, -1)).toHaveLength(42);
  });

  it("never carries another user's payments, whatever ids are asked for", async () => {
    const { u, other, theirs } = await world();
    for (const query of ["", `?account=${theirs.id}`]) {
      const { text } = await download(u, query);
      expect(text).not.toContain("Somebody Else");
      expect(text).toContain("Example Payer");
    }
    const { text } = await download(other);
    expect(text).toContain("Somebody Else");
    expect(text).not.toContain("Example Payer");
  });
});
