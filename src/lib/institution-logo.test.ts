import { describe, expect, it } from "vitest";
import {
  avatarClass,
  institutionInitials,
  logoBackground,
} from "./institution-logo";

describe("institution avatar", () => {
  it("derives initials", () => {
    expect(institutionInitials("Example Bank")).toBe("EB");
    expect(institutionInitials("example")).toBe("EX");
    expect(institutionInitials("  ")).toBe("?");
  });
  it("picks a stable theme colour", () => {
    expect(avatarClass("Example Bank")).toBe(avatarClass("Example Bank"));
    expect(avatarClass("x")).toMatch(/^bg-chart-[1-5]$/);
  });
});

describe("logo background", () => {
  it("darkens a colour that is too light for white initials", () => {
    expect(logoBackground("#059669")).toBe("#03865e");
    expect(logoBackground("#ffffff")).toMatch(/^#(7[0-6])\1\1$/);
  });

  it("keeps a dark enough colour and no colour", () => {
    expect(logoBackground("#2563eb")).toBe("#2563eb");
    expect(logoBackground("#000000")).toBe("#000000");
    expect(logoBackground(null)).toBeNull();
  });
});
