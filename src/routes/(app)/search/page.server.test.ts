import { describe, expect, it } from "vitest";
import type { SearchResults } from "$lib/server/search/search";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { load } from "./+page.server";

useTestDB();

type User = Awaited<ReturnType<typeof createTestUser>>;

const run = async (user: User | null, query = "") =>
  (await outcome(() =>
    load(
      createTestEvent({
        user,
        url: `http://localhost/search${query}`,
      }) as never,
    ),
  )) as { type: string; value: SearchResults };

describe("search page load", () => {
  it("answers 401 without a user", async () => {
    expect(await run(null, "?q=shop")).toMatchObject({ status: 401 });
  });

  it("is empty without a query", async () => {
    const { value } = await run(await createTestUser());
    expect(value).toMatchObject({
      q: "",
      tooShort: false,
      payments: { items: [], total: 0 },
    });
  });

  it("returns the user's own matches for the trimmed query", async () => {
    const user = await createTestUser();
    const other = await createTestUser();
    const account = await seedAccount(user.id);
    const theirs = await seedAccount(other.id);
    const mine = await seedImportedTransaction(user.id, account.id, {
      counterpartyName: "Example Shop",
    });
    await seedImportedTransaction(other.id, theirs.id, {
      counterpartyName: "Example Shop",
    });
    const { value } = await run(user, "?q=%20shop%20");
    expect(value.q).toBe("shop");
    expect(value.payments.items.map((t) => t.id)).toEqual([mine.id]);
    expect(value.payments.items[0]).toMatchObject({ accountName: "Main" });
  });
});
