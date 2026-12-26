import { describe, expect, it } from "vitest";
import {
  jpegName,
  MAX_RECEIPT_BYTES,
  scaledSize,
  shrinkPhoto,
  sizeProblem,
  typeProblem,
} from "./receipt-upload";

describe("receipt upload checks", () => {
  it("takes PDFs, photos and files without a declared type", () => {
    for (const type of ["application/pdf", "image/jpeg", "image/png", ""]) {
      expect(typeProblem({ name: "a", type })).toBeNull();
    }
  });

  it("refuses other types and says what to do about HEIC", () => {
    expect(typeProblem({ name: "a.txt", type: "text/plain" })).toMatch(/PDF/);
    expect(typeProblem({ name: "a.HEIC", type: "" })).toMatch(/HEIC/);
    expect(typeProblem({ name: "a", type: "image/heif" })).toMatch(/HEIC/);
  });

  it("limits the size of a file", () => {
    expect(sizeProblem(MAX_RECEIPT_BYTES)).toBeNull();
    expect(sizeProblem(MAX_RECEIPT_BYTES + 1)).toMatch(/20 MB/);
  });
});

describe("photo scaling", () => {
  it("keeps small pictures", () => {
    expect(scaledSize(2500, 1000)).toBeNull();
  });

  it("scales the long side down and keeps the shape", () => {
    expect(scaledSize(5000, 3000)).toEqual({ width: 2500, height: 1500 });
    expect(scaledSize(3000, 4000)).toEqual({ width: 1875, height: 2500 });
    expect(scaledSize(100_000, 10)).toEqual({ width: 2500, height: 1 });
  });

  it("names the result as a JPEG", () => {
    expect(jpegName("shot.png")).toBe("shot.jpg");
    expect(jpegName("shot.JPEG")).toBe("shot.JPEG");
    expect(jpegName("shot")).toBe("shot.jpg");
  });

  it("sends the original when it cannot be scaled", async () => {
    const pdf = new File(["x"], "a.pdf", { type: "application/pdf" });
    expect(await shrinkPhoto(pdf)).toBe(pdf);
    // No createImageBitmap outside a browser.
    const photo = new File(["x"], "a.jpg", { type: "image/jpeg" });
    expect(await shrinkPhoto(photo)).toBe(photo);
  });
});
