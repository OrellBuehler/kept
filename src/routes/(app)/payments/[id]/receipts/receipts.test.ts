import { describe, expect, it } from "vitest";
import type { ReceiptView } from "$lib/receipt-types";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { seedAccount, seedImportedTransaction } from "$lib/testing/ledger";
import { useTestStore } from "$lib/testing/store";
import { actions, load } from "../../../accounts/[id]/+page.server";
import { load as paymentsLoad } from "../../+page.server";
import { GET } from "./[receiptId]/+server";

useTestDB();
useTestStore();

const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1]);
const pdf = new TextEncoder().encode("%PDF-1.4\n%%EOF");

async function setup() {
  const user = await createTestUser();
  const account = await seedAccount(user.id);
  const payment = await seedImportedTransaction(user.id, account.id);
  return { user, account, payment };
}

type Ctx = Awaited<ReturnType<typeof setup>>;

const post = (
  ctx: Ctx,
  action: "addReceipt" | "removeReceipt",
  form: Record<string, string | File | (string | File)[]>,
) =>
  outcome(() =>
    actions[action]!(
      createTestEvent({
        user: ctx.user,
        params: { id: ctx.account.id },
        form,
      }) as never,
    ),
  );

const shown = async (ctx: Ctx) => {
  const data = (await load(
    createTestEvent({
      user: ctx.user,
      params: { id: ctx.account.id },
    }) as never,
  )) as { receipts: Record<string, ReceiptView[]> };
  return data.receipts[ctx.payment.id] ?? [];
};

const get = (ctx: Ctx, receiptId: string, query = "") =>
  GET(
    createTestEvent({
      user: ctx.user,
      params: { id: ctx.payment.id, receiptId },
      url: `http://localhost/x${query}`,
    }) as never,
  ) as Promise<Response>;

describe("receipts of a payment on the pages", () => {
  it("adds several files, shows and counts them, serves and removes them", async () => {
    const ctx = await setup();
    const added = await post(ctx, "addReceipt", {
      transactionId: ctx.payment.id,
      file: [
        new File([png], "photo.png", { type: "text/html" }),
        new File([pdf], "warranty.pdf"),
      ],
    });
    expect(added.type).toBe("return");
    const [photo, warranty] = await shown(ctx);
    expect(photo).toMatchObject({
      fileName: "photo.png",
      mimeType: "image/png",
    });

    const list = (await paymentsLoad(
      createTestEvent({ user: ctx.user }) as never,
    )) as { transactions: { items: { receipts: number }[] } };
    expect(list.transactions.items.map((t) => t.receipts)).toEqual([2]);

    const image = await get(ctx, photo!.id);
    expect(image.headers.get("content-type")).toBe("image/png");
    expect(image.headers.get("content-disposition")).toMatch(/^inline/);
    expect(image.headers.get("content-security-policy")).toContain(
      "default-src 'none'",
    );
    expect(image.headers.get("x-content-type-options")).toBe("nosniff");
    expect(image.headers.get("cache-control")).toBe("private, no-store");
    const download = await get(ctx, warranty!.id, "?download");
    expect(download.headers.get("content-disposition")).toMatch(/^attachment/);

    const removed = await post(ctx, "removeReceipt", {
      transactionId: ctx.payment.id,
      receiptId: photo!.id,
    });
    expect(removed.type).toBe("return");
    expect(await shown(ctx)).toHaveLength(1);
  });

  it("attaches nothing when one of the files is refused", async () => {
    const ctx = await setup();
    const res = await post(ctx, "addReceipt", {
      transactionId: ctx.payment.id,
      file: [new File([png], "a.png"), new File(["text"], "b.png")],
    });
    expect(res).toMatchObject({
      type: "fail",
      data: {
        errors: { file: ["Choose a PDF or a photo (JPEG, PNG or WebP)."] },
      },
    });
    expect(await shown(ctx)).toEqual([]);
    expect(
      await post(ctx, "addReceipt", { transactionId: ctx.payment.id }),
    ).toMatchObject({ type: "fail" });
  });

  it("answers 404 to another user", async () => {
    const ctx = await setup();
    await post(ctx, "addReceipt", {
      transactionId: ctx.payment.id,
      file: new File([png], "a.png"),
    });
    const [receipt] = await shown(ctx);
    const stranger = await setup();
    const theirs = { ...ctx, user: stranger.user };
    expect(await outcome(() => get(theirs, receipt!.id))).toMatchObject({
      type: "error",
      status: 404,
    });
    expect(
      await post({ ...stranger, payment: ctx.payment }, "removeReceipt", {
        transactionId: ctx.payment.id,
        receiptId: receipt!.id,
      }),
    ).toMatchObject({ type: "error", status: 404 });
    expect(await shown(ctx)).toHaveLength(1);
  });
});
