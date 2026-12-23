import { describe, expect, it } from "vitest";
import { formatIban } from "$lib/iban";
import { listTransactionDetails } from "$lib/server/external-api/transactions";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import {
  EXAMPLE_IBAN,
  EXAMPLE_QRR,
  EXAMPLE_SCOR,
  EXAMPLE_SCOR_FORMATTED,
} from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { listAllTransactions, paymentTotals } from "./payments";
import { listTransactions } from "./transactions";

useTestDB();

async function seed() {
  const user = await createTestUser();
  const account = await seedAccount(user.id);
  const tx = async (
    over: Parameters<typeof seedImportedTransaction>[2],
    userId = user.id,
    accountId = account.id,
  ) => (await seedImportedTransaction(userId, accountId, over)).id;
  const byIban = await tx({ counterpartyIban: EXAMPLE_IBAN });
  const byQrr = await tx({ reference: EXAMPLE_QRR });
  const byScor = await tx({ reference: EXAMPLE_SCOR });
  const byText = await tx({ reference: "Order 12 of 2026" });
  const plain = await tx({ counterpartyName: "Example Payee" });

  const other = await createTestUser();
  const theirs = await seedAccount(other.id);
  await tx(
    { counterpartyIban: EXAMPLE_IBAN, reference: EXAMPLE_QRR },
    other.id,
    theirs.id,
  );
  return { user, account, byIban, byQrr, byScor, byText, plain };
}

describe("payment search by reference and counterparty IBAN", () => {
  it("finds them, with or without spaces and in either list", async () => {
    const s = await seed();
    const spacedQrr = EXAMPLE_QRR.replace(/(.{5})(?=.)/g, "$1 ");
    const cases: [string, string][] = [
      [EXAMPLE_IBAN, s.byIban],
      [formatIban(EXAMPLE_IBAN), s.byIban],
      [formatIban(EXAMPLE_IBAN).toLowerCase(), s.byIban],
      [EXAMPLE_IBAN.slice(4, 12), s.byIban],
      [EXAMPLE_QRR, s.byQrr],
      [spacedQrr, s.byQrr],
      [EXAMPLE_SCOR_FORMATTED, s.byScor],
      ["12 of 2026", s.byText],
    ];
    for (const [q, id] of cases) {
      const account = await listTransactions(s.user.id, s.account.id, {
        filters: { q },
      });
      expect(
        account.items.map((t) => t.id),
        q,
      ).toEqual([id]);
      const all = await listAllTransactions(s.user.id, { filters: { q } });
      expect(
        all.items.map((t) => t.id),
        q,
      ).toEqual([id]);
      expect((await paymentTotals(s.user.id, { q }))[0]!.count, q).toBe(1);
    }
  });

  it("leaves identifiers alone for fragments that would match almost all of them", async () => {
    const s = await seed();
    for (const q of ["CH", "000", "9 3"]) {
      const page = await listTransactions(s.user.id, s.account.id, {
        filters: { q },
      });
      expect(page.items, q).toEqual([]);
    }
  });

  it("gives a token no way to search them, whatever it hides", async () => {
    const s = await seed();
    const search = async (q: string, hidden: "account_numbers"[]) =>
      (
        await listTransactionDetails(
          s.user.id,
          { accountIds: null, categoryIds: null, hiddenFields: hidden },
          { q },
          "https://kept.example.org",
        )
      ).items.map((t) => t.id);
    for (const hidden of [["account_numbers" as const], []]) {
      expect(await search("example payee", hidden)).toEqual([s.plain]);
      for (const q of [
        EXAMPLE_IBAN,
        EXAMPLE_IBAN.slice(0, 8),
        formatIban(EXAMPLE_IBAN),
        EXAMPLE_QRR,
        EXAMPLE_SCOR_FORMATTED,
      ]) {
        expect(await search(q, hidden), q).toEqual([]);
      }
    }
  });
});
