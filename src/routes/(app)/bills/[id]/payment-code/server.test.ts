import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { createCanvas, loadImage } from "@napi-rs/canvas";
import { beforeAll, describe, expect, it } from "vitest";
import { prepareZXingModule, readBarcodes } from "zxing-wasm/reader";
import { minor } from "$lib/money";
import { attachDocument, updateBill } from "$lib/server/bills/bills";
import { storeDocument } from "$lib/server/bills/documents";
import { clearExtractionCache } from "$lib/server/bills/extraction";
import { billInputSchema } from "$lib/server/bills/schemas";
import { createTestUser } from "$lib/testing/auth";
import { billForm, seedBill } from "$lib/testing/bills";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { buildBillPdf } from "$lib/testing/fixtures/bills/pdf";
import {
  PLAIN_IBAN,
  QRR,
  QR_IBAN,
  SCOR,
  buildPayload,
} from "$lib/testing/fixtures/bills/payloads";
import { EXAMPLE_IBAN_THIRD } from "$lib/testing/fixtures/bill-identifiers";
import { useTestStore } from "$lib/testing/store";
import { GET } from "./+server";

beforeAll(async () => {
  const require = createRequire(import.meta.url);
  const wasm = await readFile(
    require.resolve("zxing-wasm/reader/zxing_reader.wasm"),
  );
  await prepareZXingModule({
    overrides: { wasmBinary: new Uint8Array(wasm).buffer },
    fireImmediately: true,
  });
});

async function decode(svg: string): Promise<string> {
  const image = await loadImage(Buffer.from(svg));
  const canvas = createCanvas(image.width, image.height);
  const context = canvas.getContext("2d");
  context.drawImage(image, 0, 0);
  const { data, width, height } = context.getImageData(
    0,
    0,
    canvas.width,
    canvas.height,
  );
  const [result] = await readBarcodes(
    { data, width, height, colorSpace: "srgb" } as ImageData,
    { formats: ["QRCode"] },
  );
  return result!.text;
}

describe("payment code of a bill", () => {
  useTestDB();
  useTestStore();

  const payload = buildPayload({ name: "Müller Störungsdienst AG" });
  const values = {
    creditorIban: QR_IBAN,
    reference: QRR,
    referenceType: "QRR",
    amount: "1949.75",
    message: "Invoice 2024-0815",
  };

  async function setup(
    pdfOptions: Parameters<typeof buildBillPdf>[0] = { qrPayload: payload },
    over: Record<string, string> = {},
  ) {
    clearExtractionCache();
    const user = await createTestUser();
    const bill = await seedBill(user.id);
    const document = await storeDocument(
      user.id,
      await buildBillPdf(pdfOptions),
      "bill.pdf",
      "application/pdf",
    );
    await attachDocument(user.id, bill.id, document.id);
    await updateBill(
      user.id,
      bill.id,
      billInputSchema.parse(billForm({ ...values, ...over })),
    );
    return { user, bill };
  }

  const get = (user: Awaited<ReturnType<typeof createTestUser>>, id: string) =>
    outcome(async () => {
      const response = await GET(
        createTestEvent({ user, params: { id } }) as never,
      );
      return response.json();
    });

  it("renders the printed payload byte for byte", async () => {
    const { user, bill } = await setup();
    const result = (await get(user, bill.id)) as unknown as {
      value: { state: string; svg: string; amount: number; remaining: number };
    };
    expect(result.value).toMatchObject({
      state: "ok",
      amount: minor(194975),
      remaining: minor(194975),
      currency: "CHF",
    });
    expect(await decode(result.value.svg)).toBe(payload);
  });

  it("keeps the code when only the amount was changed", async () => {
    const { user, bill } = await setup(undefined, { amount: "80.00" });
    expect(await get(user, bill.id)).toMatchObject({
      value: { state: "ok", amount: 194975, remaining: 8000 },
    });
  });

  it("picks the slip of the bill out of several", async () => {
    const instalment = buildPayload({ amount: "80.00", message: "Part 1" });
    const other = buildPayload({
      iban: PLAIN_IBAN,
      referenceType: "NON",
      reference: "",
    });
    const { user, bill } = await setup(
      { slipPages: [[payload, instalment], [other]] },
      { amount: "80.00", message: "Part 1" },
    );
    const result = (await get(user, bill.id)) as unknown as {
      value: { svg: string };
    };
    expect(await decode(result.value.svg)).toBe(instalment);
  });

  const scor = buildPayload({
    iban: PLAIN_IBAN,
    referenceType: "SCOR",
    reference: SCOR,
  });
  const plain = { creditorIban: PLAIN_IBAN, referenceType: "SCOR" };

  it.each([
    ["reference", { ...plain, reference: "", referenceType: "NON" }],
    ["IBAN", { ...plain, creditorIban: EXAMPLE_IBAN_THIRD, reference: SCOR }],
    ["currency", { ...plain, reference: SCOR, currency: "EUR" }],
  ])("shows no code once the %s was edited", async (_what, over) => {
    const { user, bill } = await setup({ qrPayload: scor }, over);
    expect(await get(user, bill.id)).toMatchObject({
      value: { state: "changed" },
    });
  });

  it("answers 404 for a PDF without a QR code", async () => {
    const { user, bill } = await setup({ bodyLines: ["Example letter"] });
    expect(await get(user, bill.id)).toMatchObject({ status: 404 });
  });

  it("answers 404 for another user's bill", async () => {
    const { bill } = await setup();
    const stranger = await createTestUser();
    expect(await get(stranger, bill.id)).toMatchObject({ status: 404 });
  });
});
