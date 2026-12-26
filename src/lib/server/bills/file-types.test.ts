import { describe, expect, it } from "vitest";
import {
  HEIC_MESSAGE,
  RECEIPT_TYPE_MESSAGE,
  extensionMatches,
  sniffReceiptType,
} from "./file-types";

const bytes = (...parts: (string | number[])[]) =>
  new Uint8Array(
    parts.flatMap((p) =>
      typeof p === "string" ? [...p].map((c) => c.charCodeAt(0)) : p,
    ),
  );

describe("sniffReceiptType", () => {
  it.each([
    ["application/pdf", bytes("%PDF-1.4\n")],
    ["image/jpeg", bytes([0xff, 0xd8, 0xff, 0xe0])],
    ["image/png", bytes([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])],
    ["image/webp", bytes("RIFF", [0, 0, 0, 0], "WEBPVP8 ")],
  ])("reads %s from the content", (type, content) => {
    expect(sniffReceiptType(content)).toBe(type);
  });

  it.each(["heic", "heix", "mif1"])(
    "names HEIC (%s) as unsupported",
    (brand) => {
      expect(() =>
        sniffReceiptType(bytes([0, 0, 0, 24], "ftyp", brand, [0, 0, 0, 0])),
      ).toThrow(HEIC_MESSAGE);
    },
  );

  it.each([
    ["text", bytes("hello")],
    ["gif", bytes("GIF89a")],
    ["a RIFF that is not WebP", bytes("RIFF", [0, 0, 0, 0], "WAVE")],
    ["avif", bytes([0, 0, 0, 24], "ftypmif1", [0, 0, 0, 0], "avif")],
    ["svg", bytes("<svg xmlns='http://www.w3.org/2000/svg'/>")],
    ["a truncated PNG", bytes([0x89, 0x50])],
  ])("refuses %s", (_, content) => {
    expect(() => sniffReceiptType(content)).toThrow(RECEIPT_TYPE_MESSAGE);
  });

  it("knows which names fit a type", () => {
    expect(extensionMatches("a.JPEG", "image/jpeg")).toBe(true);
    expect(extensionMatches("a.html", "image/jpeg")).toBe(false);
  });
});
