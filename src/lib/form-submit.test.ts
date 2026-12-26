import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { failureMessage, foldErrors, submitHandler } from "./form-submit";

describe("submitHandler", () => {
  it("applies a successful result in place instead of navigating to the action", async () => {
    const update = vi.fn(() => Promise.resolve());
    const after = await submitHandler({
      setPending: () => {},
      setErrors: () => {},
    })({} as never);
    await (after as (input: unknown) => Promise<void>)({
      result: { type: "success", status: 200 },
      update,
    });
    expect(update).toHaveBeenCalledWith({ reset: false, navigate: false });
  });

  it("calls onApplied only after the page is updated", async () => {
    const calls: string[] = [];
    const after = await submitHandler({
      setPending: () => {},
      setErrors: () => {},
      onApplied: () => calls.push("applied"),
    })({} as never);
    await (after as (input: unknown) => Promise<void>)({
      result: { type: "success", status: 200 },
      update: async () => {
        calls.push("update");
      },
    });
    expect(calls).toEqual(["update", "applied"]);
  });

  it("is how every form updates: no update() call may navigate", () => {
    const offenders: string[] = [];
    const walk = (dir: string) => {
      for (const entry of readdirSync(dir, { withFileTypes: true })) {
        const path = join(dir, entry.name);
        if (entry.isDirectory()) walk(path);
        else if (
          /\.(svelte|ts)$/.test(entry.name) &&
          !/\.test\.ts$/.test(path)
        ) {
          for (const call of readFileSync(path, "utf8").matchAll(
            /await update\(([^()]*)\)/g,
          )) {
            if (!call[1]!.includes("navigate: false")) offenders.push(path);
          }
        }
      }
    };
    walk("src");
    expect(offenders).toEqual([]);
  });
});

describe("foldErrors", () => {
  it("returns errors unchanged without knownFields", () => {
    const errors = { name: ["Required."], other: ["Nope."] };
    expect(foldErrors(errors, undefined)).toEqual(errors);
  });

  it("keeps errors for rendered fields", () => {
    expect(foldErrors({ name: ["Required."] }, ["name"])).toEqual({
      name: ["Required."],
    });
  });

  it("folds unknown keys into form after existing form errors", () => {
    expect(
      foldErrors(
        {
          name: ["Required."],
          sortOrder: ["Enter a whole number."],
          form: ["Failed."],
        },
        ["name"],
      ),
    ).toEqual({
      name: ["Required."],
      form: ["Failed.", "Enter a whole number."],
    });
  });

  it("does not duplicate messages", () => {
    expect(foldErrors({ a: ["Same."], form: ["Same."] }, [])).toEqual({
      form: ["Same."],
    });
  });

  it("returns an empty object for no errors", () => {
    expect(foldErrors({}, ["name"])).toEqual({});
  });
});

describe("failureMessage", () => {
  it("uses the first error of a failed action", () => {
    expect(
      failureMessage({
        type: "failure",
        data: { errors: { categoryId: ["Pick a category."], form: ["x"] } },
      }),
    ).toBe("Pick a category.");
  });

  it("falls back for errors, redirects and empty failures", () => {
    expect(failureMessage({ type: "error" }, "Try again.")).toBe("Try again.");
    expect(
      failureMessage({ type: "failure", data: { errors: {} } }, "Fb"),
    ).toBe("Fb");
    expect(failureMessage({ type: "failure" })).toMatch(/went wrong/);
  });
});
