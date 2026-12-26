import { beforeEach, describe, expect, it, vi } from "vitest";
import { createTestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { authEvents, getDB, passkeys, recoveryCodes } from "$lib/server/db";
import { RECOVERY_CODE_COUNT, issueMissingRecoveryCodes } from "./two-factor";

const verifyReg = vi.fn();
const verifyAuth = vi.fn();
vi.mock("@simplewebauthn/server", async (orig) => ({
  ...(await orig<typeof import("@simplewebauthn/server")>()),
  verifyRegistrationResponse: (o: unknown) => verifyReg(o),
  verifyAuthenticationResponse: (o: unknown) => verifyAuth(o),
}));

const {
  beginAuthentication,
  beginRegistration,
  deletePasskey,
  finishAuthentication,
  finishRegistration,
  listPasskeys,
  renamePasskey,
  webauthnConfig,
} = await import("./passkeys");

const config = { rpID: "kept.example.org", origin: "https://kept.example.org" };

const regResponse = { id: "cred-1" } as never;
const authResponse = { id: "cred-1" } as never;

function verifiedRegistration(id = "cred-1") {
  return {
    verified: true,
    registrationInfo: {
      credential: {
        id,
        publicKey: new Uint8Array([1, 2, 3]),
        counter: 0,
        transports: ["internal"],
      },
      credentialDeviceType: "multiDevice",
      credentialBackedUp: true,
    },
  };
}

describe("webauthnConfig", () => {
  it("derives rp id and origin from ORIGIN", () => {
    expect(
      webauthnConfig(
        new URL("http://internal:3000/x"),
        "https://kept.example.org/",
      ),
    ).toEqual(config);
  });

  it("falls back to the request url without ORIGIN", () => {
    expect(webauthnConfig(new URL("http://localhost:5173/x"), "")).toEqual({
      rpID: "localhost",
      origin: "http://localhost:5173",
    });
  });
});

describe("passkeys", () => {
  useTestDB();
  beforeEach(() => {
    verifyReg.mockReset();
    verifyAuth.mockReset();
  });

  it("registration options exclude existing credentials and require user verification", async () => {
    const u = await createTestUser();
    verifyReg.mockResolvedValue(verifiedRegistration());
    await finishRegistration(u.id, "Laptop", regResponse, "ch", config);
    const options = await beginRegistration(u, config);
    expect(options.rp.id).toBe(config.rpID);
    expect(options.excludeCredentials?.map((c) => c.id)).toEqual(["cred-1"]);
    expect(options.authenticatorSelection?.userVerification).toBe("required");
  });

  it("stores a verified registration with the expected origin and logs an event", async () => {
    const u = await createTestUser();
    verifyReg.mockResolvedValue(verifiedRegistration());
    const p = await finishRegistration(
      u.id,
      "Laptop",
      regResponse,
      "ch",
      config,
    );
    expect(p).toMatchObject({ name: "Laptop", deviceType: "multiDevice" });
    expect(verifyReg).toHaveBeenCalledWith(
      expect.objectContaining({
        expectedChallenge: "ch",
        expectedOrigin: config.origin,
        expectedRPID: config.rpID,
        requireUserVerification: true,
      }),
    );
    expect(await listPasskeys(u.id)).toHaveLength(1);
    expect((await getDB().select().from(authEvents))[0]).toMatchObject({
      type: "passkey_added",
      userId: u.id,
    });
  });

  it("rejects unverified, throwing and duplicate registrations", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    verifyReg.mockResolvedValueOnce({ verified: false });
    expect(
      await finishRegistration(u.id, "x", regResponse, "ch", config),
    ).toBeNull();
    verifyReg.mockRejectedValueOnce(new Error("bad origin"));
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    expect(
      await finishRegistration(u.id, "x", regResponse, "ch", config),
    ).toBeNull();
    warn.mockRestore();
    verifyReg.mockResolvedValue(verifiedRegistration());
    expect(
      await finishRegistration(u.id, "a", regResponse, "ch", config),
    ).not.toBeNull();
    expect(
      await finishRegistration(other.id, "b", regResponse, "ch", config),
    ).toBeNull();
    expect(await listPasskeys(other.id)).toHaveLength(0);
  });

  it("lets exactly one of two parallel registrations of one credential win", async () => {
    const u = await createTestUser();
    const other = await createTestUser();
    verifyReg.mockResolvedValue(verifiedRegistration());
    const results = await Promise.all([
      finishRegistration(u.id, "a", regResponse, "ch", config),
      finishRegistration(other.id, "b", regResponse, "ch", config),
    ]);
    expect(results.filter((r) => r !== null)).toHaveLength(1);
    expect(await getDB().select().from(passkeys)).toHaveLength(1);
    expect(
      (await getDB().select().from(authEvents)).filter(
        (e) => e.type === "passkey_added",
      ),
    ).toHaveLength(1);
  });

  async function registered() {
    const u = await createTestUser();
    verifyReg.mockResolvedValue(verifiedRegistration());
    await finishRegistration(u.id, "Laptop", regResponse, "ch", config);
    return u;
  }

  it("authenticates a known credential and updates counter and last use", async () => {
    const u = await registered();
    verifyAuth.mockResolvedValue({
      verified: true,
      authenticationInfo: { newCounter: 7 },
    });
    expect(await finishAuthentication(authResponse, "ch", config, null)).toBe(
      u.id,
    );
    expect((await getDB().select().from(passkeys))[0]).toMatchObject({
      counter: 7,
    });
    expect((await listPasskeys(u.id))[0].lastUsedAt).toBeInstanceOf(Date);
  });

  it("keeps authenticators that always report a zero counter working", async () => {
    const u = await registered();
    verifyAuth.mockResolvedValue({
      verified: true,
      authenticationInfo: { newCounter: 0 },
    });
    expect(await finishAuthentication(authResponse, "ch", config, null)).toBe(
      u.id,
    );
    expect(await finishAuthentication(authResponse, "ch", config, null)).toBe(
      u.id,
    );
  });

  it("rejects a counter that did not advance past the stored one", async () => {
    await registered();
    await getDB().update(passkeys).set({ counter: 9 });
    verifyAuth.mockResolvedValue({
      verified: true,
      authenticationInfo: { newCounter: 9 },
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    expect(
      await finishAuthentication(authResponse, "ch", config, null),
    ).toBeNull();
    verifyAuth.mockResolvedValue({
      verified: true,
      authenticationInfo: { newCounter: 0 },
    });
    expect(
      await finishAuthentication(authResponse, "ch", config, null),
    ).toBeNull();
    warn.mockRestore();
    expect((await getDB().select().from(passkeys))[0].counter).toBe(9);
  });

  it("lets only one of two parallel assertions with the same counter through", async () => {
    const u = await registered();
    verifyAuth.mockImplementation(async () => {
      await new Promise((r) => setTimeout(r, 1));
      return { verified: true, authenticationInfo: { newCounter: 6 } };
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const results = await Promise.all([
      finishAuthentication(authResponse, "ch", config, null),
      finishAuthentication(authResponse, "ch", config, null),
    ]);
    warn.mockRestore();
    expect(results.filter((r) => r === u.id)).toHaveLength(1);
    expect(results.filter((r) => r === null)).toHaveLength(1);
    expect((await getDB().select().from(passkeys))[0].counter).toBe(6);
  });

  it("refuses unknown credentials, other users' credentials and failed verification", async () => {
    const u = await registered();
    const other = await createTestUser();
    verifyAuth.mockResolvedValue({
      verified: true,
      authenticationInfo: { newCounter: 1 },
    });
    expect(
      await finishAuthentication(
        { id: "unknown" } as never,
        "ch",
        config,
        null,
      ),
    ).toBeNull();
    expect(
      await finishAuthentication(authResponse, "ch", config, other.id),
    ).toBeNull();
    expect(await finishAuthentication(authResponse, "ch", config, u.id)).toBe(
      u.id,
    );
    verifyAuth.mockResolvedValue({ verified: false });
    expect(
      await finishAuthentication(authResponse, "ch", config, null),
    ).toBeNull();
    verifyAuth.mockRejectedValue(new Error("counter"));
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    expect(
      await finishAuthentication(authResponse, "ch", config, null),
    ).toBeNull();
    warn.mockRestore();
  });

  it("scopes authentication options to the user's credentials", async () => {
    const u = await registered();
    const own = await beginAuthentication(u.id, config);
    expect(own.allowCredentials?.map((c) => c.id)).toEqual(["cred-1"]);
    expect(own.userVerification).toBe("required");
    const open = await beginAuthentication(null, config);
    expect(open.allowCredentials).toBeUndefined();
  });

  it("renames and deletes only the owner's passkeys", async () => {
    const u = await registered();
    const other = await createTestUser();
    const id = (await listPasskeys(u.id))[0].id;
    await expect(renamePasskey(other.id, id, "x")).rejects.toThrow();
    await expect(deletePasskey(other.id, id)).rejects.toThrow();
    await renamePasskey(u.id, id, "Phone");
    expect((await listPasskeys(u.id))[0].name).toBe("Phone");
    await deletePasskey(u.id, id);
    expect(await listPasskeys(u.id)).toHaveLength(0);
  });

  it("the recovery codes go with the last passkey, not before", async () => {
    const u = await registered();
    verifyReg.mockResolvedValue(verifiedRegistration("cred-2"));
    await finishRegistration(u.id, "Phone", regResponse, "ch", config);
    await issueMissingRecoveryCodes(u.id);
    const [a, b] = await listPasskeys(u.id);
    await deletePasskey(u.id, a.id);
    expect(await getDB().select().from(recoveryCodes)).toHaveLength(
      RECOVERY_CODE_COUNT,
    );
    await expect(deletePasskey(u.id, a.id)).rejects.toThrow();
    await deletePasskey(u.id, b.id);
    expect(await getDB().select().from(recoveryCodes)).toHaveLength(0);
  });
});
