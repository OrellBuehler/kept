import type { Component } from "svelte";

export type NavHref =
  | "/(app)"
  | "/(app)/accounts"
  | "/(app)/payments"
  | "/(app)/investments"
  | "/(app)/pillar-3a"
  | "/(app)/pension"
  | "/(app)/import"
  | "/(app)/bills"
  | "/(app)/budgets"
  | "/(app)/forecast"
  | "/(app)/goals"
  | "/(app)/recurring"
  | "/(app)/taxes"
  | "/(app)/health"
  | "/(app)/review"
  | "/(app)/reports"
  | "/(app)/settings/account";

export type NavItem = {
  href: NavHref;
  label: string;
  icon: Component;
  badge?: number;
};

export const NAV_GROUP_KEYS = ["planning", "wealth", "year-end"] as const;
export type NavGroupKey = (typeof NAV_GROUP_KEYS)[number];

export const NAV_COOKIE = "kept-nav-open";

export function parseNavOpen(cookie: string | undefined): NavGroupKey[] {
  const open = cookie?.split(".") ?? [];
  return NAV_GROUP_KEYS.filter((key) => open.includes(key));
}

export type NavGroup = {
  key: NavGroupKey;
  label: string;
  items: NavItem[];
};
