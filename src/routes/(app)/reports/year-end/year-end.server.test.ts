import { and, eq } from "drizzle-orm";
import { strFromU8, unzipSync } from "fflate";
import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { allocate } from "$lib/server/bills/allocations";
import { storeDocument } from "$lib/server/bills/documents";
import { createCategory } from "$lib/server/categories";
import { bills, documents, getDB } from "$lib/server/db";
import { yearEndFolder } from "$lib/server/export/year-end";
import { getStore } from "$lib/server/storage";
import { createSnapshot } from "$lib/server/ledger";
import { addManualContribution } from "$lib/server/pillar3a";
import { setCategoryDeduction } from "$lib/server/tax/deductions";
import { createTestUser } from "$lib/testing/auth";
import { seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { EXAMPLE_IBAN as IBAN } from "$lib/testing/fixtures/bill-identifiers";
import {
  archiveAccountOn,
  seedAccount,
  seedImportedTransaction,
} from "$lib/testing/ledger";
import { pdfText } from "$lib/testing/pdf";
import { seedPillar3aAccount, seedPortfolio } from "$lib/testing/pillar3a";
import { useTestStore } from "$lib/testing/store";
import { GET } from "./+server";

type User = Awaited<ReturnType<typeof createTestUser>>;

const call = (user: User, query: string) =>
  outcome(() =>
    GET(
      createTestEvent({
        user,
        url: `http://localhost/reports/year-end${query}`,
      }) as never,
    ),
  );

async function unpack(stream: ReadableStream<Uint8Array>) {
  const files = unzipSync(
    new Uint8Array(await new Response(stream).arrayBuffer()),
  );
  return {
    names: Object.keys(files).sort(),
    file: (name: string) => files[name]!,
    text: (name: string) => strFromU8(files[name]!),
  };
}

const rows = (csv: string) => csv.split("\r\n").slice(1, -1);

const pdf = (label: string) => new TextEncoder().encode(`%PDF-1.4 ${label}`);

async function billWithDocument(
  userId: string,
  label: string,
  over: Parameters<typeof seedBill>[1],
) {
  const bill = await seedBill(userId, { creditorName: label, ...over });
  const document = await storeDocument(
    userId,
    pdf(label),
    `${label}.pdf`,
    "application/pdf",
  );
  await getDB()
    .update(bills)
    .set({ documentId: document.id })
    .where(and(eq(bills.userId, userId), eq(bills.id, bill.id)));
  return { bill, document };
}

async function world() {
  const u = await createTestUser();
  const other = await createTestUser();
  const main = await seedAccount(u.id, {
    name: "Daily",
    iban: IBAN,
    openingBalance: minor(100000),
    openingDate: "2025-01-01",
  });
  const gifts = await createCategory(u.id, {
    name: "Gifts",
    kind: "expense",
    parentId: null,
    color: null,
    icon: null,
  });
  await setCategoryDeduction(u.id, gifts.id, "donations");
  const pay = (bookingDate: string, amount: number, over = {}) =>
    seedImportedTransaction(u.id, main.id, {
      bookingDate,
      amount: minor(amount),
      ...over,
    });

  // A tax bill of 2025 and a tax bill of another year.
  await billWithDocument(u.id, "Example Tax Office", {
    taxYear: 2025,
    issueDate: "2025-02-01",
  });
  await billWithDocument(u.id, "Older Tax Office", {
    taxYear: 2024,
    issueDate: "2024-02-01",
  });
  // A donation bill paid in 2025, and one paid with a payment tagged for 2025.
  const donation = await billWithDocument(u.id, "Example Charity", {
    issueDate: "2025-05-02",
  });
  const gift = await pay("2025-05-03", -10000, {
    categoryId: gifts.id,
    counterpartyName: "Example Charity",
  });
  await allocate(u.id, donation.bill.id, gift.id, minor(10000), "user");
  const tagged = await billWithDocument(u.id, "Example Municipality", {
    issueDate: "2025-12-20",
  });
  const late = await pay("2026-01-05", -10000, { taxYear: 2025 });
  await allocate(u.id, tagged.bill.id, late.id, minor(10000), "user");
  // Nothing to do with taxes.
  await billWithDocument(u.id, "Example Utilities", {
    issueDate: "2025-03-01",
  });
  await seedBill(u.id, {
    creditorName: "Paper Bill",
    taxYear: 2025,
    dueDate: "2025-06-30",
  });

  await billWithDocument(other.id, "Stranger Tax Office", {
    taxYear: 2025,
    issueDate: "2025-02-01",
  });
  await seedAccount(other.id, { name: "Stranger Account" });

  const threeA = await seedPillar3aAccount(u.id);
  const portfolio = await seedPortfolio(u.id, threeA.id);
  await addManualContribution(u.id, {
    portfolioId: portfolio.id,
    date: "2025-11-30",
    amount: minor(200000),
    kind: "ordinary",
    gapYears: [],
    note: "=note",
  });
  return { u, other, main, gift };
}

const EXPECTED_DOCUMENTS = [
  "documents/2025-02-01 Example Tax Office.pdf",
  "documents/2025-05-02 Example Charity.pdf",
  "documents/2025-12-20 Example Municipality.pdf",
];

describe("year-end folder", () => {
  useTestDB();
  useTestStore();

  it("downloads as a ZIP attachment", async () => {
    const { u } = await world();
    const r = await call(u, "?year=2025");
    expect(r.type).toBe("return");
    const response = (r as { value: Response }).value;
    expect(response.headers.get("Content-Type")).toBe("application/zip");
    expect(response.headers.get("Content-Disposition")).toMatch(
      /^attachment; filename="kept-year-end-2025-\d{4}-\d{2}-\d{2}\.zip"$/,
    );
    expect(response.headers.get("Cache-Control")).toBe("private, no-store");
    const folder = await unpack(response.body!);
    expect(folder.names).toContain("README.txt");
  });

  it("holds the reports, the tables and the documents of the year", async () => {
    const { u } = await world();
    const { body, fileName } = await yearEndFolder(u.id, 2025, {
      today: "2026-10-15",
    });
    expect(fileName).toBe("kept-year-end-2025-2026-10-15.zip");
    const folder = await unpack(body);
    expect(folder.names).toEqual(
      [
        "README.txt",
        "balances-2025-12-31.csv",
        "deductions-2025.csv",
        "deductions-2025.pdf",
        "pillar-3a-2025.csv",
        "tax-payments-2025.pdf",
        ...EXPECTED_DOCUMENTS,
      ].sort(),
    );
    expect(folder.text(EXPECTED_DOCUMENTS[1]!)).toBe(
      "%PDF-1.4 Example Charity",
    );
    expect(await pdfText(folder.file("tax-payments-2025.pdf"))).toContain(
      "Tax 2025",
    );
    expect(await pdfText(folder.file("deductions-2025.pdf"))).toContain(
      "Example Charity",
    );
    expect(rows(folder.text("deductions-2025.csv"))).toEqual([
      '"2025-05-03","Donations","Example Charity","Daily","Gifts",100.00,"CHF","yes"',
      '"2025-11-30","Pillar 3a contributions","Portfolio A","Retirement 3a",,2000.00,"CHF","yes"',
    ]);
    expect(rows(folder.text("pillar-3a-2025.csv"))).toEqual([
      '"2025-11-30","Portfolio A","Retirement 3a",,"Ordinary","",2000.00,"CHF","\'=note","yes"',
    ]);
    expect(rows(folder.text("balances-2025-12-31.csv"))).toEqual([
      `"2025-12-31","Daily",,"Current","${IBAN}",900.00,"CHF",100,900.00,`,
      '"2025-12-31","Retirement 3a",,"Pillar 3a",,,"CHF",100,,"No balance recorded for this date"',
    ]);
    const readme = folder.text("README.txt");
    expect(readme).toContain("Year-end folder 2025");
    expect(readme).toContain("documents: 3 from bills");
    expect(readme).toContain(
      "Bills without a document in Kept\r\n- 2025-06-30 Paper Bill",
    );
    expect(readme).not.toContain("could not be read");
    for (const name of folder.names) {
      expect(folder.text(name)).not.toContain("Stranger");
      expect(name).not.toContain("Stranger");
    }
  });

  it("gives each user their own folder", async () => {
    const { other } = await world();
    const folder = await unpack((await yearEndFolder(other.id, 2025)).body);
    expect(folder.names.filter((n) => n.startsWith("documents/"))).toEqual([
      "documents/2025-02-01 Stranger Tax Office.pdf",
    ]);
    expect(folder.text("balances-2025-12-31.csv")).not.toContain("Daily");
    expect(folder.text("deductions-2025.csv")).not.toContain("Charity");
  });

  it("names the documents it cannot read, and keeps the rest", async () => {
    const { u } = await world();
    const gone = await getDB()
      .select({ storageKey: documents.storageKey })
      .from(documents)
      .where(
        and(
          eq(documents.userId, u.id),
          eq(documents.fileName, "Example Charity.pdf"),
        ),
      );
    await getStore().delete(`documents/${gone[0]!.storageKey}`);
    const folder = await unpack((await yearEndFolder(u.id, 2025)).body);
    expect(folder.names.filter((n) => n.startsWith("documents/"))).toEqual([
      EXPECTED_DOCUMENTS[0],
      EXPECTED_DOCUMENTS[2],
    ]);
    expect(folder.text("README.txt")).toContain(
      `Missing: these documents could not be read\r\n- ${EXPECTED_DOCUMENTS[1]}`,
    );
  });

  it("names the documents that do not fit", async () => {
    const { u } = await world();
    const folder = await unpack(
      (await yearEndFolder(u.id, 2025, { maxDocumentBytes: 40 })).body,
    );
    expect(folder.names.filter((n) => n.startsWith("documents/"))).toEqual([
      EXPECTED_DOCUMENTS[0],
    ]);
    const readme = folder.text("README.txt");
    expect(readme).toContain("Missing: the folder holds at most");
    expect(readme).toContain(`- ${EXPECTED_DOCUMENTS[1]}`);
    expect(readme).toContain(`- ${EXPECTED_DOCUMENTS[2]}`);
  });

  it("leaves out the tax report when the year has none", async () => {
    const u = await createTestUser();
    const folder = await unpack(
      (await yearEndFolder(u.id, 2025, { today: "2026-10-15" })).body,
    );
    expect(folder.names).toEqual([
      "README.txt",
      "balances-2025-12-31.csv",
      "deductions-2025.csv",
      "deductions-2025.pdf",
      "pillar-3a-2025.csv",
    ]);
    expect(folder.text("README.txt")).toContain(
      "There is no tax payments report",
    );
  });

  it("uses today's balances while the year is running", async () => {
    const u = await createTestUser();
    await seedAccount(u.id);
    const folder = await unpack(
      (await yearEndFolder(u.id, 2026, { today: "2026-10-15" })).body,
    );
    expect(rows(folder.text("balances-2026-10-15.csv"))).toHaveLength(1);
    expect(folder.text("README.txt")).toContain(
      "2026 is not over: balances are as of 2026-10-15.",
    );
  });

  it("leaves a balance blank when nothing was recorded by then", async () => {
    const u = await createTestUser();
    const imported = await seedAccount(u.id, { name: "Imported since" });
    await seedImportedTransaction(u.id, imported.id, {
      bookingDate: "2026-02-01",
      amount: minor(5000),
    });
    await createSnapshot(u.id, imported.id, {
      date: "2026-02-28",
      amount: minor(905000),
      note: null,
    });
    const emptied = await seedAccount(u.id, { name: "Emptied" });
    await seedImportedTransaction(u.id, emptied.id, {
      bookingDate: "2025-02-01",
      amount: minor(5000),
    });
    await seedImportedTransaction(u.id, emptied.id, {
      bookingDate: "2025-03-01",
      amount: minor(-5000),
    });
    await seedAccount(u.id, {
      name: "Given balance",
      openingBalance: minor(1200),
    });
    const folder = await unpack(
      (await yearEndFolder(u.id, 2025, { today: "2026-10-15" })).body,
    );
    expect(rows(folder.text("balances-2025-12-31.csv"))).toEqual([
      '"2025-12-31","Imported since",,"Current",,,"CHF",100,,"No balance recorded for this date"',
      '"2025-12-31","Emptied",,"Current",,0.00,"CHF",100,0.00,',
      '"2025-12-31","Given balance",,"Current",,12.00,"CHF",100,12.00,',
    ]);
  });

  it("lists the accounts that existed at the end of the year", async () => {
    const u = await createTestUser();
    const closedBefore = await seedAccount(u.id, { name: "Closed before" });
    const closedAfter = await seedAccount(u.id, {
      name: "Closed after",
      openingDate: "2025-01-01",
    });
    await archiveAccountOn(u.id, closedBefore.id, "2025-06-01");
    await archiveAccountOn(u.id, closedAfter.id, "2026-02-01");
    await seedAccount(u.id, {
      name: "Opened on New Year",
      openingBalance: minor(5000),
      openingDate: "2026-01-01",
    });
    await seedAccount(u.id, {
      name: "Opened later",
      openingBalance: minor(7000),
      openingDate: "2026-03-01",
    });
    const known = await seedAccount(u.id, {
      name: "Older balance",
      openingBalance: minor(7000),
      openingDate: "2026-03-01",
    });
    await createSnapshot(u.id, known.id, {
      date: "2025-12-31",
      amount: minor(4200),
      note: null,
    });
    const folder = await unpack(
      (await yearEndFolder(u.id, 2025, { today: "2026-10-15" })).body,
    );
    expect(rows(folder.text("balances-2025-12-31.csv"))).toEqual([
      '"2025-12-31","Closed after",,"Current",,0.00,"CHF",100,0.00,',
      '"2025-12-31","Opened on New Year",,"Current",,50.00,"CHF",100,50.00,',
      '"2025-12-31","Opened later",,"Current",,,"CHF",100,,"No balance recorded for this date"',
      '"2025-12-31","Older balance",,"Current",,42.00,"CHF",100,42.00,',
    ]);
  });

  it("answers 400 without a usable year", async () => {
    const u = await createTestUser();
    for (const query of ["", "?year=", "?year=25", "?year=../etc"]) {
      expect(await call(u, query), query).toEqual({
        type: "error",
        status: 400,
      });
    }
  });
});
