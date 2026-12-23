import { describe, expect, it, vi } from "vitest";
import { revertChange } from "$lib/server/audit";
import {
  getDB,
  paperlessConnections,
  paperlessInstances,
} from "$lib/server/db";
import { createTestUser } from "$lib/testing/auth";
import {
  asWeb,
  describeChanges,
  entriesOf,
  type ChangeCase,
} from "$lib/testing/change-log";
import { useTestDB } from "$lib/testing/db";
import {
  deleteConnection,
  rotateWebhookSecret,
  saveConnection,
  setBillSourceRow,
  setEnabled,
} from "./connection";

const logFails = vi.hoisted(() => ({ on: false }));
vi.mock("$lib/server/audit/record", async (original) => {
  const real = await original<typeof import("$lib/server/audit/record")>();
  const check = () => {
    if (logFails.on) throw new Error("log failed");
  };
  return {
    ...real,
    recordChange: async (...args: Parameters<typeof real.recordChange>) => {
      check();
      return await real.recordChange(...args);
    },
    recordUpdate: async (...args: Parameters<typeof real.recordUpdate>) => {
      check();
      return await real.recordUpdate(...args);
    },
  };
});

useTestDB();

const PAPERLESS_URL = "https://paperless.example.org";
const TOKEN = "synthetic-token-value";

const connect = (userId: string, over: Record<string, unknown> = {}) =>
  saveConnection(userId, {
    baseUrl: PAPERLESS_URL,
    token: TOKEN,
    allowInsecureTls: false,
    ...over,
  });

const cases: ChangeCase[] = [
  {
    action: "integration.create",
    async arrange(userId) {
      return {
        act: () => connect(userId),
        expected: () => ({
          summary: "Paperless-ngx",
          after: {
            syncEnabled: true,
            allowInsecureTls: false,
            billSource: null,
            fieldMapping: null,
          },
        }),
      };
    },
  },
  {
    action: "integration.update",
    async arrange(userId) {
      await connect(userId);
      return {
        act: () => setEnabled(userId, false),
        expected: () => ({
          before: { syncEnabled: true },
          after: { syncEnabled: false },
        }),
      };
    },
  },
  {
    action: "integration.update",
    async arrange(userId) {
      await connect(userId);
      return {
        act: () =>
          setBillSourceRow(userId, { kind: "tag", id: 1, label: "Bills" }),
        expected: () => ({
          before: { billSource: null },
          after: { billSource: { kind: "tag", id: 1, label: "Bills" } },
        }),
      };
    },
  },
  {
    action: "integration.update",
    async arrange(userId) {
      await connect(userId);
      return {
        act: () =>
          connect(userId, {
            baseUrl: "https://documents.example.org",
            token: "another-synthetic-token",
          }),
        expected: () => ({
          before: { addressChanged: false, tokenChanged: false },
          after: { addressChanged: true, tokenChanged: true },
        }),
      };
    },
  },
  {
    action: "integration.update",
    async arrange(userId) {
      await connect(userId);
      return {
        act: () => rotateWebhookSecret(userId),
        expected: () => ({
          before: { webhookSecretRotated: false },
          after: { webhookSecretRotated: true },
        }),
      };
    },
  },
  {
    action: "integration.delete",
    async arrange(userId) {
      await connect(userId);
      return {
        act: () => deleteConnection(userId),
        expected: () => ({
          before: expect.objectContaining({ syncEnabled: true }),
          after: null,
        }),
      };
    },
  },
];

describeChanges(cases, {
  dump: async () => [
    await getDB().select().from(paperlessConnections),
    await getDB().select().from(paperlessInstances),
  ],
  failLog: (on) => {
    logFails.on = on;
  },
});

describe("the change log of the connection", () => {
  it("never keeps a token, address or webhook secret", async () => {
    const user = await createTestUser();
    const { webhookSecret } = await asWeb(user, () => connect(user.id));
    const rotated = await asWeb(user, () => rotateWebhookSecret(user.id));
    await asWeb(user, () =>
      connect(user.id, {
        baseUrl: "https://documents.example.org",
        token: "another-synthetic-token",
      }),
    );
    const [row] = await getDB().select().from(paperlessConnections);
    await asWeb(user, () => deleteConnection(user.id));

    const entries = await entriesOf(user.id);
    expect(entries).toHaveLength(4);
    const written = JSON.stringify(entries);
    for (const secret of [
      TOKEN,
      "another-synthetic-token",
      "example.org",
      webhookSecret!,
      rotated,
      row!.tokenEncrypted,
      row!.webhookToken,
      row!.webhookSecretHash,
    ]) {
      expect(written).not.toContain(secret);
    }
  });

  it("records nothing when a save changes nothing", async () => {
    const user = await createTestUser();
    const save = async () => {
      await connect(user.id);
      await setEnabled(user.id, true);
    };
    await asWeb(user, save);
    const before = (await entriesOf(user.id)).length;
    await asWeb(user, save);
    expect(await entriesOf(user.id)).toHaveLength(before);
  });

  it("offers no undo", async () => {
    const user = await createTestUser();
    await asWeb(user, () => connect(user.id));
    const [entry] = await entriesOf(user.id);
    await expect(revertChange(user.id, entry!.id)).rejects.toMatchObject({
      reason: "not_revertible",
    });
  });
});
