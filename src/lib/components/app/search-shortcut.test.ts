import { describe, expect, it } from "vitest";
import { isSearchShortcut } from "./search-shortcut";

const press = (key: string, extra: object = {}) => ({
  key,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  defaultPrevented: false,
  isComposing: false,
  ...extra,
});
const idle = { typing: false, dialogOpen: false };
const typing = { typing: true, dialogOpen: false };
const dialog = { typing: false, dialogOpen: true };

describe("isSearchShortcut", () => {
  it("takes Ctrl+K and Cmd+K from anywhere", () => {
    for (const context of [idle, typing, dialog]) {
      expect(isSearchShortcut(press("k", { ctrlKey: true }), context)).toBe(
        true,
      );
      expect(isSearchShortcut(press("K", { metaKey: true }), context)).toBe(
        true,
      );
    }
  });

  it("takes a slash only outside fields and dialogs", () => {
    expect(isSearchShortcut(press("/"), idle)).toBe(true);
    expect(isSearchShortcut(press("/", { shiftKey: true }), idle)).toBe(true);
    expect(isSearchShortcut(press("/"), typing)).toBe(false);
    expect(isSearchShortcut(press("/"), dialog)).toBe(false);
  });

  it("leaves other keys and combinations alone", () => {
    for (const event of [
      press("k"),
      press("k", { ctrlKey: true, shiftKey: true }),
      press("k", { ctrlKey: true, altKey: true }),
      press("/", { ctrlKey: true }),
      press("/", { metaKey: true }),
      press("/", { defaultPrevented: true }),
      press("k", { ctrlKey: true, isComposing: true }),
    ]) {
      expect(isSearchShortcut(event, idle)).toBe(false);
    }
  });
});
