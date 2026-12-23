import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { diffRows } from "$lib/changes";
import {
  getChange,
  listChanges,
  resolveReferences,
  revertChange,
  runAsActor,
  type ChangeAction,
  type ChangeEntry,
} from "$lib/server/audit";
import { transaction } from "$lib/server/db";
import { apiAuthFailureLimiter } from "$lib/server/external-api/gate";
import { mcpTokenLimiter } from "$lib/server/mcp/gate";
import { createTestUser, type TestUser } from "./auth";
import { seedToken } from "./external-api";
import { seedAccount } from "./ledger";
import { callTool } from "./mcp";

export const entriesOf = async (userId: string): Promise<ChangeEntry[]> =>
  (await listChanges(userId, { limit: 200 })).items;

export const asWeb = <T>(u: { id: string }, fn: () => Promise<T>): Promise<T> =>
  runAsActor({ kind: "web", userId: u.id }, fn);

/** The rows the change log page shows for an entry, amounts as "CHF 1000". */
export const shownRows = async (userId: string, entry: ChangeEntry) =>
  diffRows(entry, {
    refs: await resolveReferences(userId, [entry]),
    amount: (value, currency) => `${currency} ${value}`,
    quantity: String,
    date: String,
    dateTime: String,
    iban: String,
  });

export interface ChangeCase {
  action: ChangeAction;
  /** Sets the data up; returns the mutation and what its one entry must hold, given what it returned. */
  arrange(userId: string): Promise<{
    act: () => Promise<unknown>;
    expected: (result: never) => Record<string, unknown>;
  }>;
}

export interface ChangeCaseOptions {
  /** The rows the mutations write, to tell whether a failed one left anything behind. */
  dump: () => Promise<unknown>;
  /** Makes recording a change throw (the caller mocks the audit module). */
  failLog: (on: boolean) => void;
}

/** What every recorded mutation owes: actor and values, atomicity, and privacy. */
export function describeChanges(
  cases: ChangeCase[],
  { dump, failLog }: ChangeCaseOptions,
) {
  describe.each(cases)("$action", ({ action, arrange }) => {
    let user: TestUser;
    let arranged: Awaited<ReturnType<ChangeCase["arrange"]>>;
    let seeded: number;

    beforeEach(async () => {
      user = await createTestUser();
      arranged = await arrange(user.id);
      seeded = (await entriesOf(user.id)).length;
    });
    afterEach(() => {
      failLog(false);
      mcpTokenLimiter.reset();
      apiAuthFailureLimiter.reset();
    });

    const added = async () => {
      const all = await entriesOf(user.id);
      return all.slice(0, all.length - seeded);
    };

    it("records one entry with the actor and the values", async () => {
      const result = await asWeb(user, arranged.act);
      const entries = await added();
      expect(entries).toHaveLength(1);
      expect(entries[0]).toMatchObject({
        action,
        actor: { kind: "web", tokenId: null },
        ...arranged.expected(result as never),
      });
    });

    it("shows every amount with its currency", async () => {
      await asWeb(user, arranged.act);
      const [entry] = await added();
      const rows = await shownRows(user.id, entry!);
      expect(JSON.stringify(rows)).not.toContain("minor units");
    });

    it("writes the change and the entry together or not at all", async () => {
      const data = await dump();
      failLog(true);
      await expect(asWeb(user, arranged.act)).rejects.toThrow("log failed");
      expect(await dump()).toEqual(data);
      expect(await added()).toEqual([]);

      failLog(false);
      await expect(
        transaction(async () => {
          await asWeb(user, arranged.act);
          throw new Error("later step failed");
        }),
      ).rejects.toThrow("later step failed");
      expect(await dump()).toEqual(data);
      expect(await added()).toEqual([]);
    });

    it("is invisible to another user", async () => {
      await asWeb(user, arranged.act);
      const [entry] = await added();
      const other = await createTestUser();
      expect(await entriesOf(other.id)).toEqual([]);
      await expect(getChange(other.id, entry!.id)).rejects.toThrow("not found");
      await expect(revertChange(other.id, entry!.id)).rejects.toMatchObject({
        reason: "not_found",
      });
      const refs = await resolveReferences(other.id, [entry!]);
      expect(Object.values(refs).flatMap((r) => Object.keys(r))).toEqual([]);
    });

    it("is not shown to a restricted token, and never with values", async () => {
      const restrictedToken = async (userId: string) => {
        const elsewhere = await seedAccount(userId, { name: "Elsewhere" });
        return await seedToken(userId, ["changes:revert"], {
          accountIds: [elsewhere.id],
          hiddenFields: ["amounts"],
        });
      };
      const { token } = await restrictedToken(user.id);
      await asWeb(user, arranged.act);
      const [entry] = await added();
      const listed = await callTool(token, "list_changes");
      expect(listed.isError, listed.text).toBe(false);
      expect(listed.data.items).toEqual([]);
      const reverted = await callTool(token, "revert_change", {
        changeId: entry!.id,
      });
      expect(reverted.isError).toBe(true);
      expect(reverted.text).toMatch(/not found/i);

      // Even an entry attributed to the token itself names fields, not values.
      const other = await createTestUser();
      const redo = await arrange(other.id);
      const own = await restrictedToken(other.id);
      await runAsActor(
        { kind: "mcp", userId: other.id, tokenId: own.info.id },
        redo.act,
      );
      const items = (await callTool(own.token, "list_changes")).data
        .items as Record<string, unknown>[];
      expect(items).toHaveLength(1);
      expect(items[0]).toMatchObject({ action, summary: null });
      expect(items[0]).not.toHaveProperty("before");
      expect(items[0]).not.toHaveProperty("after");
    });
  });
}
