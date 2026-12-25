import { describe, expect, it } from "vitest";
import { datePresets } from "./date-presets";

const ranges = (today: string) =>
  Object.fromEntries(
    datePresets(today).map((p) => [p.key, [p.from, p.to] as const]),
  );

describe("datePresets", () => {
  it("covers whole months and years", () => {
    expect(ranges("2026-05-17")).toEqual({
      "this-month": ["2026-05-01", "2026-05-31"],
      "last-month": ["2026-04-01", "2026-04-30"],
      "this-year": ["2026-01-01", "2026-12-31"],
      "last-year": ["2025-01-01", "2025-12-31"],
    });
  });

  it("reaches into the previous year in January", () => {
    expect(ranges("2026-01-01")["last-month"]).toEqual([
      "2025-12-01",
      "2025-12-31",
    ]);
  });

  it("ends February on the 29th in a leap year", () => {
    expect(ranges("2028-03-31")["last-month"]).toEqual([
      "2028-02-01",
      "2028-02-29",
    ]);
    expect(ranges("2028-02-29")["this-month"]).toEqual([
      "2028-02-01",
      "2028-02-29",
    ]);
    expect(ranges("2027-02-10")["this-month"]).toEqual([
      "2027-02-01",
      "2027-02-28",
    ]);
  });
});
