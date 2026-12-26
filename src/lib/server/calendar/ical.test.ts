import { describe, expect, it } from "vitest";
import {
  buildCalendar,
  escapeText,
  foldLine,
  type CalendarEvent,
} from "./ical";

const octets = (s: string) => new TextEncoder().encode(s).length;
const unfold = (s: string) => s.replaceAll("\r\n ", "");

const event: CalendarEvent = {
  uid: "bill-1@kept",
  updatedAt: Date.UTC(2026, 0, 2, 3, 4, 5, 678),
  date: "2026-12-31",
  summary: "Pay Example Supplier",
  description: "first\nsecond",
  url: "https://kept.test/bills/1",
};

describe("escapeText", () => {
  it("escapes backslashes, separators and newlines", () => {
    expect(escapeText("a\\b;c,d\ne\r\nf\rg")).toBe(
      "a\\\\b\\;c\\,d\\ne\\nf\\ng",
    );
  });

  it("drops other control characters", () => {
    expect(escapeText("a\u0000b\u0007c\td")).toBe("abc\td");
  });
});

describe("foldLine", () => {
  it("leaves a line of 75 octets alone", () => {
    const line = "x".repeat(75);
    expect(foldLine(line)).toBe(line);
  });

  it("folds longer lines at 75 octets including the leading space", () => {
    const line = "x".repeat(200);
    const parts = foldLine(line).split("\r\n");
    expect(parts.map(octets)).toEqual([75, 75, 52]);
    expect(unfold(foldLine(line))).toBe(line);
  });

  it("never splits a multi-byte character", () => {
    for (const char of ["ü", "€", "𝄞"]) {
      for (let pad = 70; pad < 76; pad++) {
        const line = "x".repeat(pad) + char.repeat(40);
        const folded = foldLine(line);
        for (const part of folded.split("\r\n")) {
          expect(octets(part)).toBeLessThanOrEqual(75);
          expect(part).not.toMatch(/\p{Surrogate}/u);
        }
        expect(unfold(folded)).toBe(line);
      }
    }
  });
});

describe("buildCalendar", () => {
  it("writes an all-day event with CRLF line endings", () => {
    const ics = buildCalendar("Kept", [event]);
    expect(ics.replaceAll("\r\n", "")).not.toMatch(/[\r\n]/);
    expect(ics.endsWith("END:VCALENDAR\r\n")).toBe(true);
    expect(ics.split("\r\n")).toEqual([
      "BEGIN:VCALENDAR",
      "VERSION:2.0",
      "PRODID:-//Kept//Kept//EN",
      "CALSCALE:GREGORIAN",
      "METHOD:PUBLISH",
      "NAME:Kept",
      "X-WR-CALNAME:Kept",
      "REFRESH-INTERVAL;VALUE=DURATION:PT6H",
      "X-PUBLISHED-TTL:PT6H",
      "BEGIN:VEVENT",
      "UID:bill-1@kept",
      "DTSTAMP:20260102T030405Z",
      "DTSTART;VALUE=DATE:20261231",
      "DTEND;VALUE=DATE:20270101",
      "SUMMARY:Pay Example Supplier",
      "DESCRIPTION:first\\nsecond",
      "URL:https://kept.test/bills/1",
      "TRANSP:TRANSPARENT",
      "CLASS:PRIVATE",
      "END:VEVENT",
      "END:VCALENDAR",
      "",
    ]);
  });

  it("gives the same output for the same data", () => {
    expect(buildCalendar("Kept", [event])).toBe(
      buildCalendar("Kept", [{ ...event }]),
    );
  });
});
