import { describe, expect, it } from "vitest";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import {
  QR_IBAN,
  QRR,
  buildPayload,
} from "$lib/testing/fixtures/bills/payloads";
import { BAD_QR_IBAN_CHECK } from "$lib/testing/fixtures/bill-identifiers";
import { POST } from "./+server";

type User = Awaited<ReturnType<typeof createTestUser>>;

const post = (
  user: User | null,
  text: string,
  headers: Record<string, string> = {},
) =>
  outcome(() =>
    POST(
      createTestEvent({
        user,
        url: "http://localhost/api/bills/read-code",
        body: JSON.stringify({ text }),
        headers: {
          "content-type": "application/json",
          origin: "http://localhost",
          ...headers,
        },
      }) as never,
    ),
  );

describe("read-code endpoint", () => {
  useTestDB();

  it("requires a session", async () => {
    expect(await post(null, buildPayload())).toMatchObject({
      type: "error",
      status: 401,
    });
  });

  it("answers the draft of a QR-bill, with CRLF line breaks too", async () => {
    const user = await createTestUser();
    for (const text of [
      buildPayload(),
      buildPayload().replaceAll("\n", "\r\n"),
    ]) {
      const result = await post(user, text);
      expect(result.type).toBe("return");
      const res = (result as { value: Response }).value;
      expect(await res.json()).toMatchObject({
        draft: {
          kind: "invoice",
          creditorName: "Example Energy Ltd",
          creditorIban: QR_IBAN,
          amount: "1949.75",
          currency: "CHF",
          issueDate: "2024-03-15",
          dueDate: "2024-04-14",
          reference: QRR,
          referenceType: "QRR",
          message: "Invoice 2024-0815",
          invoiceNumber: "INV-0815",
        },
        extraction: { source: "qr", warnings: [] },
      });
    }
  });

  it("refuses text that is not a QR-bill, an invalid IBAN and too long a text", async () => {
    const user = await createTestUser();
    for (const text of [
      "https://example.org",
      buildPayload({ iban: BAD_QR_IBAN_CHECK }),
      buildPayload() + "x".repeat(2000),
    ]) {
      expect(await post(user, text)).toMatchObject({
        type: "error",
        status: 422,
      });
    }
  });

  it("takes JSON from its own origin only", async () => {
    const user = await createTestUser();
    expect(
      await post(user, buildPayload(), { origin: "https://example.org" }),
    ).toMatchObject({ type: "error", status: 403 });
    expect(
      await post(user, buildPayload(), { "content-type": "text/plain" }),
    ).toMatchObject({ type: "error", status: 415 });
  });
});
