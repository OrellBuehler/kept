import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { version } from "../package.json";

const script = fileURLToPath(new URL("./release-version.sh", import.meta.url));
const run = (...args: string[]) =>
  execFileSync(script, args, { encoding: "utf8", stdio: "pipe" }).trim();

describe("release version", () => {
  it("is the version the latest changelog entry names", () => {
    const changelog = readFileSync(
      fileURLToPath(new URL("../CHANGELOG.md", import.meta.url)),
      "utf8",
    );
    const released = [...changelog.matchAll(/^## (.+)$/gm)]
      .map((match) => match[1])
      .filter((heading) => heading !== "Unreleased");
    expect(released[0]).toBe(version);
  });

  it("accepts a tag that names the package.json version", () => {
    expect(run()).toBe(version);
    expect(run(`v${version}`)).toBe(version);
    expect(run(version)).toBe(version);
  });

  it("rejects any other tag", () => {
    expect(() => run("v999.0.0")).toThrow(/does not match/);
  });
});
