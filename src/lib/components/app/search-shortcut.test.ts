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
const idle = { typing: false, unsaved: false, dialogOpen: false, apple: false };
const typing = { ...idle, typing: true };
const editing = { ...typing, unsaved: true };
const dialog = { ...idle, dialogOpen: true };
const ctrlK = press("k", { ctrlKey: true });
const cmdK = press("K", { metaKey: true });

describe("isSearchShortcut", () => {
  it("takes Ctrl+K, also from a search field", () => {
    expect(isSearchShortcut(ctrlK, idle)).toBe(true);
    expect(isSearchShortcut(ctrlK, typing)).toBe(true);
    expect(isSearchShortcut(cmdK, idle)).toBe(false);
  });

  it("takes Cmd+K on Apple devices, where Ctrl+K deletes to the end of the line", () => {
    expect(isSearchShortcut(cmdK, { ...typing, apple: true })).toBe(true);
    expect(isSearchShortcut(ctrlK, { ...typing, apple: true })).toBe(false);
  });

  it("never leaves a form being filled in or an open dialog", () => {
    for (const context of [editing, dialog]) {
      expect(isSearchShortcut(ctrlK, context)).toBe(false);
      expect(isSearchShortcut(cmdK, { ...context, apple: true })).toBe(false);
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
