import { eq } from "drizzle-orm";
import { describe, expect, it } from "vitest";
import {
  deductionYearMigration,
  first,
  getDB,
  transactions,
} from "$lib/server/db";
import { minor } from "$lib/money";
import { addTaxCredit, setTransactionTaxYear } from "$lib/server/tax/tax";
import { taxCreditInputSchema } from "$lib/server/tax/schemas";
import { addManualContribution } from "$lib/server/pillar3a";
import {
  makeQrr,
  seedPillar3aAccount,
  seedPortfolio,
} from "$lib/testing/pillar3a";
import { listChanges } from "$lib/server/audit";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import * as list from "./+page.server";
import * as detail from "./[year]/+page.server";

type User = Awaited<ReturnType<typeof createTestUser>>;

const runList = (user: User, form: Record<string, string>) =>
  outcome(() => list.actions.create(createTestEvent({ user, form }) as never));
const loadDetail = (user: User, year: string) =>
  outcome(() =>
    detail.load(createTestEvent({ user, params: { year } }) as never),
  );
const runDetail = (
  name: keyof typeof detail.actions,
  user: User,
  year: string,
  form: Record<string, string> = {},
) =>
  outcome(() =>
    detail.actions[name]!(
      createTestEvent({ user, params: { year }, form }) as never,
    ),
  );

const yearForm = (over: Record<string, string> = {}) => ({
  year: "2025",
  authority: "Example Tax Office",
  currency: "CHF",
  assessedTotal: "3000.00",
  notes: "",
  ...over,
});

describe("taxes routes", () => {
  useTestDB();

  it("creates a year and redirects to it, rejecting bad input", async () => {
    const u = await createTestUser();
    const bad = await runList(u, yearForm({ year: "25" }));
    expect(bad).toMatchObject({ type: "fail", status: 400 });
    expect(bad.type === "fail" && bad.data).toMatchObject({
      errors: { year: expect.any(Array) },
    });

    const ok = await runList(u, yearForm());
    expect(ok).toMatchObject({ type: "redirect", location: "/taxes/2025" });

    const listed = await outcome(() =>
      list.load(createTestEvent({ user: u }) as never),
    );
    const years = (listed as { value: { years: { year: number }[] } }).value
      .years;
    expect(years.map((y) => y.year)).toEqual([2025]);
  });

  it("says whether a listed year has statement lines, even ones that net to zero", async () => {
    const u = await createTestUser();
    await runList(u, yearForm());
    const listed = async () =>
      (
        (await outcome(() =>
          list.load(createTestEvent({ user: u }) as never),
        )) as {
          value: {
            years: {
              hasStatement: boolean;
              balance: { creditedByOffice: number };
            }[];
          };
        }
      ).value.years[0]!;
    expect((await listed()).hasStatement).toBe(false);

    for (const amount of ["100.00", "-100.00"]) {
      await runDetail("addCredit", u, "2025", {
        bookingDate: "2025-03-11",
        amount,
        reference: "",
        description: "",
      });
    }
    const after = await listed();
    expect(after.balance.creditedByOffice).toBe(0);
    expect(after.hasStatement).toBe(true);
  });

  it("shows the reconciliation, adds and deletes statement lines", async () => {
    const u = await createTestUser();
    const account = await seedAccount(u.id);
    const tx = await seedImportedTransaction(u.id, account.id, {
      amount: minor(-100000),
      bookingDate: "2025-03-10",
    });
    await runList(u, yearForm());
    expect(
      await runDetail("tag", u, "2025", { transactionId: tx.id }),
    ).toMatchObject({ type: "return" });

    const bad = await runDetail("addCredit", u, "2025", {
      bookingDate: "2025-03-11",
      amount: "abc",
    });
    expect(bad).toMatchObject({ type: "fail", status: 400 });
    expect(
      await runDetail("addCredit", u, "2025", {
        bookingDate: "2025-03-11",
        amount: "1000.00",
        reference: "",
        description: "",
      }),
    ).toMatchObject({ type: "return" });

    const loaded = await loadDetail(u, "2025");
    const rec = (
      loaded as {
        value: {
          reconciliation: {
            reconciled: boolean;
            rows: { office: { id: string } | null }[];
          };
        };
      }
    ).value.reconciliation;
    expect(rec.reconciled).toBe(true);

    const creditId = rec.rows[0]!.office!.id;
    expect(
      await runDetail("deleteCredit", u, "2025", { creditId }),
    ).toMatchObject({ type: "return" });
    expect(
      await runDetail("untag", u, "2025", { transactionId: tx.id }),
    ).toMatchObject({
      type: "return",
    });
  });

  it("edits a statement line and records the change", async () => {
    const u = await createTestUser();
    await runList(u, yearForm());
    const line = await addTaxCredit(
      u.id,
      2025,
      taxCreditInputSchema("CHF").parse({
        bookingDate: "2025-03-11",
        amount: "10.00",
        reference: "OLD",
      }),
    );
    const form = {
      creditId: line.id,
      bookingDate: "2025-04-02",
      amount: "-25.50",
      reference: "",
      description: "Repaid",
    };

    const bad = await runDetail("updateCredit", u, "2025", {
      ...form,
      amount: "0",
    });
    expect(bad).toMatchObject({
      type: "fail",
      status: 400,
      data: {
        action: "updateCredit",
        errors: { amount: [expect.any(String)] },
      },
    });

    const other = await createTestUser();
    await runList(other, yearForm());
    expect(await runDetail("updateCredit", other, "2025", form)).toMatchObject({
      type: "error",
      status: 404,
    });
    await runList(u, yearForm({ year: "2024" }));
    expect(await runDetail("updateCredit", u, "2024", form)).toMatchObject({
      type: "error",
      status: 404,
    });

    expect(await runDetail("updateCredit", u, "2025", form)).toEqual({
      type: "return",
      value: { success: true, action: "updateCredit" },
    });
    const loaded = await loadDetail(u, "2025");
    expect(
      (loaded as { value: { reconciliation: { rows: unknown[] } } }).value
        .reconciliation.rows,
    ).toEqual([
      expect.objectContaining({
        office: {
          id: line.id,
          date: "2025-04-02",
          amount: -2550,
          reference: null,
          description: "Repaid",
        },
      }),
    ]);

    const changes = (await listChanges(u.id, { entityId: line.id })).items;
    expect(changes.map((c) => c.action).sort()).toEqual([
      "tax_credit.create",
      "tax_credit.update",
    ]);
    expect(changes.find((c) => c.action === "tax_credit.update")).toMatchObject(
      {
        summary: "Tax year 2025",
        before: { amount: 1000, bookingDate: "2025-03-11", reference: "OLD" },
        after: { amount: -2550, bookingDate: "2025-04-02", reference: null },
      },
    );
  });

  it("answers 404 for an unknown year or a malformed one", async () => {
    const u = await createTestUser();
    expect(await loadDetail(u, "2025")).toMatchObject({
      type: "error",
      status: 404,
    });
    expect(await loadDetail(u, "abcd")).toMatchObject({
      type: "error",
      status: 404,
    });
  });

  it("deletes a year's details and returns to the list", async () => {
    const u = await createTestUser();
    await runList(u, yearForm());
    expect(await runDetail("deleteYear", u, "2025")).toMatchObject({
      type: "redirect",
      location: "/taxes",
    });
  });

  it("keeps users apart", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    const accountA = await seedAccount(a.id);
    const tx = await seedImportedTransaction(a.id, accountA.id, {
      amount: minor(-1000),
    });
    await setTransactionTaxYear(a.id, tx.id, 2025);
    await runList(a, yearForm());
    const line = await addTaxCredit(
      a.id,
      2025,
      taxCreditInputSchema("CHF").parse({
        bookingDate: "2025-03-11",
        amount: "10.00",
      }),
    );

    expect(await loadDetail(b, "2025")).toMatchObject({
      type: "error",
      status: 404,
    });
    expect(
      await runDetail("deleteCredit", b, "2025", { creditId: line.id }),
    ).toMatchObject({ type: "error", status: 404 });
    expect(
      await runDetail("tag", b, "2025", { transactionId: tx.id }),
    ).toMatchObject({ type: "error", status: 404 });
    expect(
      await runDetail("untag", b, "2025", { transactionId: tx.id }),
    ).toMatchObject({ type: "error", status: 404 });
    expect(await runDetail("deleteYear", b, "2025")).toMatchObject({
      type: "error",
      status: 404,
    });

    const stillThere = await loadDetail(a, "2025");
    expect(
      (stillThere as { value: { reconciliation: { balance: object } } }).value
        .reconciliation.balance,
    ).toMatchObject({ paidByMe: 1000, creditedByOffice: 1000 });
  });

  it("adds a pillar 3a summary only for users who track pillar 3a", async () => {
    const u = await createTestUser();
    await runList(u, yearForm({ year: "2025" }));
    const none = await loadDetail(u, "2025");
    expect(
      (none as { value: { pillar3a: unknown } }).value.pillar3a,
    ).toBeNull();

    const acc = await seedPillar3aAccount(u.id);
    const p = await seedPortfolio(u.id, acc.id);
    await addManualContribution(
      u.id,
      {
        portfolioId: p.id,
        date: "2025-05-01",
        amount: minor(100_000),
        kind: "ordinary",
        gapYears: [],
        note: null,
      },
      "2026-10-04",
    );
    const some = await loadDetail(u, "2025");
    expect((some as { value: { pillar3a: unknown } }).value.pillar3a).toEqual({
      limit: 725_800,
      limitUnconfirmed: false,
      ordinary: 100_000,
      buyIn: 0,
      deductible: 100_000,
      excluded: 0,
    });

    const other = await createTestUser();
    await runList(other, yearForm({ year: "2025" }));
    expect(
      (await loadDetail(other, "2025")) as { value: { pillar3a: unknown } },
    ).toMatchObject({ value: { pillar3a: null } });
  });

  it("keeps an excluded 3a payment in the limit figures but not in deductible", async () => {
    const u = await createTestUser();
    await runList(u, yearForm({ year: "2025" }));
    const acc = await seedPillar3aAccount(u.id);
    await seedPortfolio(u.id, acc.id, { depositReference: makeQrr(1) });
    const current = await seedAccount(u.id);
    await seedImportedTransaction(u.id, current.id, {
      bookingDate: "2025-05-01",
      amount: minor(-100_000),
      currency: "CHF",
      reference: makeQrr(1),
      deductionExcluded: true,
    });
    const res = await loadDetail(u, "2025");
    expect((res as { value: { pillar3a: unknown } }).value.pillar3a).toEqual({
      limit: 725_800,
      limitUnconfirmed: false,
      ordinary: 100_000,
      buyIn: 0,
      deductible: 0,
      excluded: 100_000,
    });
  });

  it("shows and resolves the reclassification notice per user", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    await runList(u, yearForm({ year: "2024" }));
    await runList(other, yearForm({ year: "2024" }));
    const mine = await seedAccount(u.id);
    const theirs = await seedAccount(other.id);
    const moved = async (userId: string, accountId: string) => {
      const t = await seedImportedTransaction(userId, accountId, {
        deductionYear: 2024,
      });
      await getDB()
        .insert(deductionYearMigration)
        .values({ userId, transactionId: t.id, oldTaxYear: 2024 });
      return t;
    };
    const tx = await moved(u.id, mine.id);
    const theirTx = await moved(other.id, theirs.id);
    const count = async (user: User) =>
      (
        (await loadDetail(user, "2024")) as {
          value: { deductionMoves: number };
        }
      ).value.deductionMoves;
    expect(await count(u)).toBe(1);
    expect(await count(other)).toBe(1);

    await runDetail("undoDeductionMoves", u, "2024");

    const row = async (id: string) =>
      (await first(
        getDB()
          .select()
          .from(transactions)
          .where(eq(transactions.id, id))
          .limit(1),
      ))!;
    expect(await row(tx.id)).toMatchObject({
      taxYear: 2024,
      deductionYear: null,
    });
    expect(await count(u)).toBe(0);
    expect(await row(theirTx.id)).toMatchObject({
      taxYear: null,
      deductionYear: 2024,
    });
    expect(await count(other)).toBe(1);

    await runDetail("dismissDeductionMoves", other, "2024");
    expect(await count(other)).toBe(0);
    expect(await row(theirTx.id)).toMatchObject({ deductionYear: 2024 });
  });
});
