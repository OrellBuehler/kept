import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { localToday } from "$lib/server/ledger/balances";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedAccount } from "$lib/testing/ledger";
import { actions, load } from "./+page.server";

type User = Awaited<ReturnType<typeof createTestUser>>;
const run = (
  name: keyof typeof actions,
  user: User,
  form: Record<string, string>,
) => outcome(() => actions[name](createTestEvent({ user, form }) as never));

const loaded = async (user: User) =>
  (await load(createTestEvent({ user }) as never)) as Exclude<
    Awaited<ReturnType<typeof load>>,
    void
  >;

describe("goals page", () => {
  useTestDB();

  it("creates, updates and deletes through the form actions", async () => {
    const user = await createTestUser();
    const account = await seedAccount(user.id, {
      openingBalance: minor(2_500),
    });
    const form = { name: "Bike", accountId: account.id, target: "100" };

    expect(await run("create", user, form)).toMatchObject({
      type: "return",
      value: { success: true, action: "create" },
    });
    const data = await loaded(user);
    expect(data.today).toBe(localToday());
    expect(data.goals[0]).toMatchObject({
      name: "Bike",
      saved: 2_500,
      percent: 25,
      targetDate: null,
    });
    expect(data.accounts[0]).toMatchObject({ value: 2_500, free: 0 });

    const id = data.goals[0]!.id;
    await run("update", user, { ...form, id, name: "E-bike" });
    expect((await loaded(user)).goals[0]!.name).toBe("E-bike");

    await run("delete", user, { id });
    expect((await loaded(user)).goals).toEqual([]);
  });

  it("reports field errors and hides another user's goals", async () => {
    const user = await createTestUser();
    const other = await createTestUser();
    const account = await seedAccount(user.id);
    const form = { name: "Bike", accountId: account.id, target: "100" };
    await run("create", user, form);
    const id = (await loaded(user)).goals[0]!.id;

    expect(await run("create", user, { ...form, name: "" })).toMatchObject({
      type: "fail",
      status: 400,
      data: { action: "create", errors: { name: expect.any(Array) } },
    });
    expect(await run("create", user, { ...form, target: "x" })).toMatchObject({
      type: "fail",
      data: { errors: { target: expect.any(Array) } },
    });
    expect((await loaded(other)).goals).toEqual([]);
    expect(await run("delete", other, { id })).toEqual({
      type: "error",
      status: 404,
    });
  });
});
