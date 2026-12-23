/**
 * What the revert handlers share. A handler runs inside the revert transaction
 * (which holds `lock`), checks that the data still looks the way the entry left
 * it, performs the inverse change (it never writes the change log itself) and
 * returns the entry the revert should write.
 */
import { isDeepStrictEqual } from "node:util";
import type { DB } from "$lib/server/db";
import { LedgerError } from "$lib/server/ledger/errors";
import { ledgerLock } from "$lib/server/ledger/lock";
import {
  entityTypeOf,
  opOf,
  RevertError,
  type ChangeAction,
  type ChangeEntry,
  type ChangeOp,
  type Snapshot,
} from "./types";

export type Tx = Pick<DB, "select" | "insert" | "update" | "delete">;

/** The change a revert makes, as the entry it writes. */
export interface Inverse {
  action: ChangeAction;
  entityId: string;
  summary: string | null;
  before?: Snapshot | null;
  after?: Snapshot | null;
  /** Work that must follow the commit (file removal); a failure is logged, never fails the revert. */
  postCommit?: () => Promise<void>;
}

export interface RevertContext {
  tx: Tx;
  userId: string;
  entry: ChangeEntry;
  /** What could not be restored along with the entry. */
  warnings: string[];
}

export interface RevertHandler {
  /** The one lock key the revert transaction takes. */
  lock(userId: string, entry: ChangeEntry): string;
  /** Why this entry can never be reverted, judged from the entry alone. */
  blocker(entry: ChangeEntry): string | null;
  revert(ctx: RevertContext): Promise<Inverse>;
}

export const conflict = (message: string) =>
  new RevertError("conflict", message);

export function snapshotOf(value: Snapshot | null, what: string): Snapshot {
  if (value === null) {
    throw new RevertError(
      "not_revertible",
      `This entry has no saved ${what}, so it cannot be undone.`,
    );
  }
  return value;
}

/** Refuses when any of `expected`'s fields differs from `current`. Names the fields, never their values. */
export function assertUnchanged(
  current: Snapshot,
  expected: Snapshot,
  what: string,
): void {
  const changed = Object.keys(expected).filter(
    (k) => !isDeepStrictEqual(current[k] ?? null, expected[k] ?? null),
  );
  if (changed.length > 0) {
    throw conflict(
      `${what} was changed after this entry (${changed.join(", ")}). Not undone, so that later changes are not lost.`,
    );
  }
}

export function without(snapshot: Snapshot, ...keys: string[]): Snapshot {
  const copy: Snapshot = { ...snapshot };
  for (const k of keys) delete copy[k];
  return copy;
}

/** Runs a LedgerError of a shared validation as a refused revert. */
export async function asConflict<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn();
  } catch (err) {
    if (err instanceof LedgerError && !(err instanceof RevertError)) {
      throw conflict(err.message);
    }
    throw err;
  }
}

/** An entity as a revert finds it now. */
export interface Current {
  /** What the entry's `after` is compared with. */
  fields: Snapshot;
  /** What a delete entry keeps. */
  deleted: Snapshot;
  summary: string;
}

export interface EntitySteps<S extends Current> {
  /** "The trade", for refusals. */
  what: string;
  find(ctx: RevertContext): Promise<S | undefined>;
  remove(ctx: RevertContext, current: S): Promise<void>;
  /** Sets `values`, the earlier values of the changed fields, and returns the entity as it is then. */
  update(ctx: RevertContext, current: S, values: Snapshot): Promise<S>;
  /** Recreates what a delete entry saved, under its old id. */
  restore(ctx: RevertContext, saved: Snapshot): Promise<S>;
  /** The action the revert writes, for an entity with more verbs than create, update and delete. */
  action?(op: Exclude<ChangeOp, "other">, state: Snapshot): ChangeAction | null;
}

/**
 * The revert of an entity that stands on its own, under the ledger lock. Its
 * refusals of the inverse change (a LedgerError) reach the person as they are.
 */
export function entityHandler<S extends Current>(
  steps: EntitySteps<S>,
): RevertHandler {
  return {
    lock: (userId) => ledgerLock(userId),
    blocker: () => null,
    async revert(ctx) {
      const { entry } = ctx;
      const action = (op: Exclude<ChangeOp, "other">, state: Snapshot) =>
        steps.action?.(op, state) ??
        (`${entityTypeOf(entry.action as ChangeAction)}.${op}` as ChangeAction);
      const op = opOf(entry.action);
      if (op === "delete") {
        const saved = snapshotOf(entry.before, "state");
        if (await steps.find(ctx)) {
          throw conflict(`${steps.what} exists again already.`);
        }
        const restored = await steps.restore(ctx, saved);
        return {
          action: action("create", restored.fields),
          entityId: entry.entityId,
          summary: restored.summary,
          after: restored.fields,
        };
      }
      const after = snapshotOf(entry.after, "state");
      const current = await steps.find(ctx);
      if (!current) throw conflict(`${steps.what} no longer exists.`);
      assertUnchanged(current.fields, after, steps.what);
      if (op === "create") {
        await steps.remove(ctx, current);
        return {
          action: action("delete", current.fields),
          entityId: entry.entityId,
          summary: current.summary,
          before: current.deleted,
        };
      }
      const before = snapshotOf(entry.before, "state");
      const updated = await steps.update(ctx, current, before);
      return {
        action: action("update", before),
        entityId: entry.entityId,
        summary: updated.summary,
        before: after,
        after: before,
      };
    },
  };
}
