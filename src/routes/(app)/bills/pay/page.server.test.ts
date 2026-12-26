import { describe, expect, it } from "vitest";
import { getBill } from "$lib/server/bills/bills";
import { createTestUser } from "$lib/testing/auth";
import { billForm, seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import {
  EXAMPLE_IBAN,
  EXAMPLE_IBAN_OTHER,
  EXAMPLE_IBAN_THIRD,
} from "$lib/testing/fixtures/bill-identifiers";
import { seedAccount } from "$lib/testing/ledger";
import { actions as editBill } from "../[id]/+page.server";
import { actions, load } from "./+page.server";
import { POST } from "./file/+server";

useTestDB();

type User = Awaited<ReturnType<typeof createTestUser>>;

const run = (
  name: keyof typeof actions,
  user: User,
  form: Record<string, string | string[]>,
) => outcome(() => actions[name]!(createTestEvent({ user, form }) as never));

const download = async (user: User, form: Record<string, string | string[]>) =>
  (await POST(
    createTestEvent({
      user,
      form,
      url: "http://localhost/bills/pay/file",
    }) as never,
  )) as Response;

async function world() {
  const user = await createTestUser();
  const account = await seedAccount(user.id, { iban: EXAMPLE_IBAN_THIRD });
  const bill = await seedBill(user.id, {
    creditorIban: EXAMPLE_IBAN,
  });
  const address = {
    billId: bill.id,
    creditorIban: bill.creditorIban!,
    creditorStreet: "Sample Street",
    creditorHouseNumber: "7",
    creditorPostalCode: "8000",
    creditorTown: "Sampletown",
    creditorCountry: "ch",
  };
  const form = {
    accountId: account.id,
    billIds: [bill.id],
    debtorName: "Sam Sample",
    when: "due",
    date: "",
  };
  return { user, account, bill, address, form };
}

describe("pay bills page", () => {
  it("loads the bills, accounts and preselection", async () => {
    const { user, account, bill } = await world();
    const data = await load(
      createTestEvent({
        user,
        url: `http://localhost/bills/pay?bill=${bill.id}&bill=other`,
      }) as never,
    );
    expect(data).toMatchObject({
      preselected: [bill.id],
      defaultAccountId: account.id,
      debtorName: user.displayName || user.username,
      recentFiles: [],
    });
  });

  it("saves an address, only with town and country and only for the owner", async () => {
    const { user, bill, address } = await world();
    expect(
      await run("saveAddress", user, { ...address, creditorTown: " " }),
    ).toMatchObject({
      type: "fail",
      data: { errors: { creditorTown: ["Enter the town."] } },
    });
    const stranger = await createTestUser();
    expect(await run("saveAddress", stranger, address)).toMatchObject({
      type: "error",
      status: 404,
    });
    await run("saveAddress", user, address);
    expect(await getBill(user.id, bill.id)).toMatchObject({
      creditorTown: "Sampletown",
      creditorCountry: "CH",
    });
  });

  it("does not save an address for an IBAN the bill no longer has", async () => {
    const { user, bill, address } = await world();
    expect(
      await run("saveAddress", user, {
        ...address,
        creditorIban: EXAMPLE_IBAN_OTHER,
      }),
    ).toMatchObject({
      type: "fail",
      data: { errors: { form: [expect.stringContaining("has changed")] } },
    });
    expect((await getBill(user.id, bill.id)).creditorTown).toBeNull();
  });

  it("downloads a file, then discards it", async () => {
    const { user, address, form } = await world();
    const blocked = await download(user, form);
    expect(blocked.status).toBe(400);
    expect(await blocked.json()).toMatchObject({
      message: expect.stringContaining("town and country"),
    });

    await run("saveAddress", user, address);
    const res = await download(user, form);
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toContain("application/xml");
    expect(res.headers.get("content-disposition")).toMatch(
      /^attachment; filename="kept-payments-\d{4}-\d{2}-\d{2}\.xml"$/,
    );
    expect(res.headers.get("cache-control")).toBe("no-store");
    expect(await res.text()).toContain("<CstmrCdtTrfInitn>");

    const data = (await load(createTestEvent({ user }) as never)) as {
      recentFiles: { id: string }[];
    };
    const id = data.recentFiles[0]!.id;
    const stranger = await createTestUser();
    expect(await run("discardFile", stranger, { id })).toMatchObject({
      type: "error",
      status: 404,
    });
    expect(await run("discardFile", user, { id })).toMatchObject({
      type: "return",
    });
  });

  it("offers the name of the newest file again, to its owner only", async () => {
    const { user, address, form } = await world();
    await run("saveAddress", user, address);
    await download(user, { ...form, debtorName: "Sam and Kim Sample" });
    const nameFor = async (who: User) =>
      (
        (await load(createTestEvent({ user: who }) as never)) as {
          debtorName: string;
        }
      ).debtorName;
    expect(await nameFor(user)).toBe("Sam and Kim Sample");
    const stranger = await createTestUser();
    expect(await nameFor(stranger)).toBe(
      stranger.displayName || stranger.username,
    );
  });

  it("keeps the address when the bill form does not send it", async () => {
    const { user, bill, address } = await world();
    await run("saveAddress", user, address);
    await editBill.update!(
      createTestEvent({
        user,
        params: { id: bill.id },
        form: billForm({ creditorIban: bill.creditorIban!, notes: "n" }),
      }) as never,
    );
    expect(await getBill(user.id, bill.id)).toMatchObject({
      creditorTown: "Sampletown",
      notes: "n",
    });
  });

  it("rejects a bad form", async () => {
    const { user, form } = await world();
    expect((await download(user, { ...form, billIds: [] })).status).toBe(400);
    expect(await run("fillAddresses", user, { billIds: [] })).toMatchObject({
      type: "fail",
    });
  });
});
