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
  it("darkens only the old palette green", () => {
    expect(logoBackground("#059669")).toBe("#047857");
    expect(logoBackground("#2563eb")).toBe("#2563eb");
    expect(logoBackground(null)).toBeNull();
  });
});
