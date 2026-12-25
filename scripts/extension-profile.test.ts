import { generateKeyPairSync } from "node:crypto";
import { describe, expect, it } from "vitest";
import { ascClient } from "../mobile/scripts/ios/asc.mjs";
import {
  CAPABILITIES,
  ensureProfile,
  explain,
} from "../mobile/scripts/ios/extension-profile.mjs";

const bundleId = "com.example.app.widgets";
const name = "Example Widgets App Store";
const now = Date.parse("2030-01-01T00:00:00Z");
const protection = CAPABILITIES["complete-data-protection"];
const { privateKey } = generateKeyPairSync("ec", {
  namedCurve: "prime256v1",
  privateKeyEncoding: { type: "pkcs8", format: "pem" },
  publicKeyEncoding: { type: "spki", format: "pem" },
});

const content = (value = protection.value) =>
  Buffer.from(
    `\x30\x80<key>${protection.entitlement}</key>\n\t<string>${value}</string>`,
  ).toString("base64");

function profile(
  id: string,
  over: {
    bundle?: string;
    cert?: string;
    expires?: string;
    state?: string;
    content?: string;
  } = {},
) {
  return {
    id,
    attributes: {
      name,
      profileType: "IOS_APP_STORE",
      profileState: over.state ?? "ACTIVE",
      expirationDate: over.expires ?? "2031-01-01T00:00:00Z",
      profileContent: over.content ?? content(),
    },
    relationships: {
      bundleId: { data: { id: over.bundle ?? "B1" } },
      certificates: { data: [{ id: over.cert ?? "C1" }] },
    },
  };
}

function capability(option: string) {
  return {
    id: "CAP1",
    attributes: {
      capabilityType: protection.type,
      settings: [
        { key: protection.setting, options: [{ key: option, enabled: true }] },
      ],
    },
  };
}

function run({
  profiles = [] as ReturnType<typeof profile>[],
  bundleIds = [{ id: "B1", attributes: { identifier: bundleId } }],
  enabled = [capability(protection.option)],
  serial = "0ab12",
} = {}) {
  const writes: string[] = [];
  const fetch = async (url: string, init: { method: string }) => {
    const { pathname } = new URL(url);
    if (init.method === "DELETE") {
      writes.push(`DELETE ${pathname}`);
      return new Response(null, { status: 204 });
    }
    if (init.method !== "GET") {
      writes.push(`${init.method} ${pathname}`);
      return Response.json({
        data: { id: "B2", attributes: { profileContent: "new" } },
      });
    }
    const data = pathname.endsWith("/bundleIdCapabilities")
      ? enabled
      : {
          "/v1/certificates": [
            { id: "C1", attributes: { serialNumber: "AB12" } },
          ],
          "/v1/bundleIds": bundleIds,
          "/v1/profiles": profiles,
        }[pathname];
    return Response.json({ data });
  };
  const asc = ascClient({ keyId: "k", issuerId: "i", privateKey, fetch });
  const result = ensureProfile(asc, {
    bundleId,
    name,
    serial,
    capabilities: [protection],
    now,
    log: () => {},
  });
  return { result, writes };
}

describe("extension provisioning profile", () => {
  it("reuses a usable profile", async () => {
    const { result, writes } = run({ profiles: [profile("P1")] });
    expect(await result).toBe(content());
    expect(writes).toEqual([]);
  });

  it("registers a missing bundle ID, ignoring longer identifiers", async () => {
    const { result, writes } = run({
      bundleIds: [{ id: "B9", attributes: { identifier: `${bundleId}.more` } }],
      enabled: [],
    });
    expect(await result).toBe("new");
    expect(writes).toEqual([
      "POST /v1/bundleIds",
      "POST /v1/bundleIdCapabilities",
      "POST /v1/profiles",
    ]);
  });

  it("corrects a weaker protection level", async () => {
    const { result, writes } = run({
      enabled: [capability("PROTECTED_UNTIL_FIRST_USER_AUTH")],
    });
    expect(await result).toBe("new");
    expect(writes).toEqual([
      "PATCH /v1/bundleIdCapabilities/CAP1",
      "POST /v1/profiles",
    ]);
  });

  it.each([
    ["expires within a day", { expires: "2030-01-01T12:00:00Z" }],
    ["lacks the certificate", { cert: "C2" }],
    ["is invalid", { state: "INVALID" }],
    ["lacks the entitlement", { content: "" }],
    ["has a weaker entitlement", { content: content("NSFileProtectionNone") }],
  ])("recreates a profile that %s", async (_, over) => {
    const { result, writes } = run({ profiles: [profile("P1", over)] });
    expect(await result).toBe("new");
    expect(writes).toEqual(["DELETE /v1/profiles/P1", "POST /v1/profiles"]);
  });

  it("keeps another bundle's profile of the same name", async () => {
    const { result, writes } = run({
      profiles: [profile("P1", { bundle: "B9" })],
    });
    expect(await result).toBe("new");
    expect(writes).toEqual(["POST /v1/profiles"]);
  });

  it("explains an unknown distribution certificate", async () => {
    const { result, writes } = run({ serial: "FFFF" });
    await expect(result).rejects.toThrow(
      "does not have the distribution certificate the export signs with",
    );
    expect(writes).toEqual([]);
  });

  it("says what to do when the API refuses the key", async () => {
    const fetch = async () => new Response("forbidden", { status: 403 });
    const asc = ascClient({ keyId: "k", issuerId: "i", privateKey, fetch });
    const error = await ensureProfile(asc, {
      bundleId,
      name,
      serial: "AB12",
    }).catch((e) => e);
    expect(explain(error, { bundleId, name })).toContain("role Admin");
  });
});
