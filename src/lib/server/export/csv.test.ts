import { describe, expect, it } from "vitest";
import { minor } from "$lib/money";
import { csvAmount, toCsv } from "./csv";

const BOM = "\uFEFF";

describe("toCsv", () => {
  it("writes a BOM, a header row and CRLF line ends", () => {
    expect(toCsv(["A", "B"], [["x", null]], "en-GB")).toBe(
      `${BOM}"A","B"\r\n"x",\r\n`,
    );
  });

  it.each(["=1+1", "+41 00", "-5", "@SUM(A1)", "\tx", "\rx"])(
    "escapes a text cell that starts like a formula: %j",
    (value) => {
      expect(toCsv(["A"], [[value]], "en-GB")).toBe(
        `${BOM}"A"\r\n"'${value}"\r\n`,
      );
    },
  );

  it("leaves other text alone and doubles quotes", () => {
    expect(toCsv(["A"], [['a "b"; c,=d\ne']], "en-GB")).toBe(
      `${BOM}"A"\r\n"a ""b""; c,=d\ne"\r\n`,
    );
  });

  it("writes amounts as numbers, negative ones too", () => {
    const rows = [
      [
        csvAmount(minor(-194975), "CHF"),
        csvAmount(minor(5), "CHF"),
        csvAmount(minor(-1200), "JPY"),
        csvAmount(minor(-1), "KWD"),
      ],
    ];
    expect(toCsv(["a", "b", "c", "d"], rows, "en-US")).toContain(
      "\r\n-1949.75,0.05,-1200,-0.001\r\n",
    );
  });

  it.each([
    ["en-GB", ",", "."],
    ["en-US", ",", "."],
    ["de-CH", ";", "."],
    ["de-DE", ";", ","],
    ["fr-CH", ";", ","],
  ] as const)(
    "splits and writes decimals for %s",
    (locale, delimiter, mark) => {
      const out = toCsv(
        ["A", "B"],
        [["x", csvAmount(minor(-150), "CHF")]],
        locale,
      );
      expect(out).toBe(
        `${BOM}"A"${delimiter}"B"\r\n"x"${delimiter}-1${mark}50\r\n`,
      );
    },
  );
});
