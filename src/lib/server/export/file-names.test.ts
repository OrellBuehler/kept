import { describe, expect, it } from "vitest";
import { extensionOf, safeFileName, uniqueName } from "./file-names";

describe("safeFileName", () => {
  it("replaces what Windows refuses", () => {
    expect(safeFileName('a<b>c:d"e/f\\g|h?i*j\u0001k')).toBe(
      "a b c d e f g h i j k",
    );
  });

  it("drops leading and trailing dots and spaces", () => {
    expect(safeFileName(" ..name. . ")).toBe("name");
    expect(safeFileName("../..")).toBe("document");
    expect(safeFileName("")).toBe("document");
  });

  it.each(["CON", "nul", "com1", "LPT9", "aux.tax"])(
    "keeps clear of the device name %s",
    (name) => {
      expect(safeFileName(name)).toBe(`_${name}`);
    },
  );

  it("keeps names that only look like devices", () => {
    expect(safeFileName("Console Ltd")).toBe("Console Ltd");
  });

  it("shortens by characters, not by halves of them", () => {
    expect(safeFileName("😀".repeat(100), 3)).toBe("😀😀😀");
    expect([...safeFileName("x".repeat(500))]).toHaveLength(80);
  });

  it("removes characters that hide what a name says", () => {
    expect(safeFileName("invoice\u202Efdp.exe")).toBe("invoice fdp.exe");
  });
});

describe("extensionOf and uniqueName", () => {
  it("takes the extension from the type, else from the name", () => {
    expect(extensionOf("application/pdf", "scan")).toBe(".pdf");
    expect(extensionOf("image/png", "scan.PNG")).toBe(".png");
    expect(extensionOf("image/png", "scan")).toBe("");
  });

  it("numbers names that differ only in case", () => {
    const taken = new Set<string>();
    expect(uniqueName(taken, "Bill", ".pdf")).toBe("Bill.pdf");
    expect(uniqueName(taken, "bill", ".pdf")).toBe("bill (2).pdf");
    expect(uniqueName(taken, "BILL", ".pdf")).toBe("BILL (3).pdf");
  });
});
