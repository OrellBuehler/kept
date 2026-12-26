import { describe, expect, it } from "vitest";
import { webcalAddress } from "./calendar-address";

describe("webcalAddress", () => {
  it("keeps host, port and path of http and https addresses", () => {
    expect(webcalAddress("https://kept.example.org/calendar/abc.ics")).toBe(
      "webcal://kept.example.org/calendar/abc.ics",
    );
    expect(webcalAddress("http://localhost:5173/calendar/abc.ics")).toBe(
      "webcal://localhost:5173/calendar/abc.ics",
    );
  });

  it("offers nothing for other addresses", () => {
    expect(webcalAddress("ftp://kept.example.org/a.ics")).toBeNull();
    expect(webcalAddress("")).toBeNull();
  });
});
