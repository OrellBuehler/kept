import { describe, expect, it } from "vitest";
import { ACCOUNT_TYPES } from "$lib/ledger-types";
import { minor } from "$lib/money";
import {
  goalProgress,
  isGoalAccountType,
  monthsUntil,
  type GoalInput,
} from "./savings-goals";

const TODAY = "2026-03-15";

const goal = (
  id: string,
  target: number,
  targetDate: string | null = null,
  seq = 1,
  accountId = "a",
): GoalInput => ({ id, accountId, target: minor(target), targetDate, seq });

const run = (balance: number, ...goals: GoalInput[]) =>
  goalProgress(goals, new Map([["a", minor(balance)]]), TODAY);

describe("goalProgress", () => {
  it("fills by date, undated last, then by age", () => {
    const out = run(
      2500,
      goal("undated", 1000, null, 1),
      goal("late", 1000, "2027-01-01", 2),
      goal("soon-second", 1000, "2026-06-01", 4),
      goal("soon-first", 1000, "2026-06-01", 3),
    );
    expect(
      ["soon-first", "soon-second", "late", "undated"].map(
        (id) => out.get(id)!.saved,
      ),
    ).toEqual([1000, 1000, 500, 0]);
  });

  it("keeps accounts apart", () => {
    const out = goalProgress(
      [goal("x", 100), goal("y", 100, null, 2, "b")],
      new Map([
        ["a", minor(100)],
        ["b", minor(30)],
      ]),
      TODAY,
    );
    expect(out.get("y")!.saved).toBe(30);
  });

  it("counts a negative or missing balance as nothing", () => {
    expect(run(-500, goal("x", 100)).get("x")).toMatchObject({
      saved: 0,
      remaining: 100,
      percent: 0,
      status: "open",
    });
    expect(
      goalProgress([goal("x", 100)], new Map(), TODAY).get("x")!.saved,
    ).toBe(0);
  });

  it("rounds the percent down and the monthly amount up", () => {
    expect(run(999, goal("x", 1000, "2026-06-15")).get("x")).toMatchObject({
      percent: 99,
      remaining: 1,
      monthsLeft: 3,
      monthly: 1,
    });
    expect(run(0, goal("x", 1000, "2026-06-15")).get("x")!.monthly).toBe(334);
  });

  it("is reached at the target, with nothing left to plan", () => {
    expect(run(100, goal("x", 100, "2026-01-01")).get("x")).toMatchObject({
      percent: 100,
      status: "reached",
      monthsLeft: null,
      monthly: null,
    });
  });

  it("is overdue only after the date has passed", () => {
    expect(run(0, goal("x", 100, "2026-03-14")).get("x")).toMatchObject({
      status: "overdue",
      monthsLeft: null,
      monthly: null,
    });
    expect(run(0, goal("x", 100, TODAY)).get("x")).toMatchObject({
      status: "open",
      monthsLeft: 1,
      monthly: 100,
    });
  });

  it("has no monthly amount without a date", () => {
    expect(run(0, goal("x", 100)).get("x")).toMatchObject({
      monthsLeft: null,
      monthly: null,
    });
  });
});

describe("monthsUntil", () => {
  it.each([
    ["2026-03-15", "2026-03-20", 1],
    ["2026-03-15", "2026-05-14", 1],
    ["2026-03-15", "2026-05-15", 2],
    ["2026-01-31", "2026-04-30", 3],
    ["2026-11-10", "2027-02-10", 3],
  ])("from %s to %s is %i", (from, to, months) => {
    expect(monthsUntil(from, to)).toBe(months);
  });
});

describe("isGoalAccountType", () => {
  it("leaves out debts and property", () => {
    expect(ACCOUNT_TYPES.filter((t) => !isGoalAccountType(t))).toEqual([
      "credit_card",
      "property",
      "mortgage",
      "loan",
    ]);
  });
});
