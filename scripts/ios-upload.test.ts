import { describe, expect, it } from "vitest";
import { AscError } from "../mobile/scripts/ios/asc.mjs";
import { waitForUpload } from "../mobile/scripts/ios/build-upload.mjs";
import { refusedTexts } from "../mobile/scripts/ios/intent-texts.mjs";

function action(description: string) {
  return {
    actions: {
      Example: {
        identifier: "LogApplePayIntent",
        systemProtocols: ["com.apple.link.systemProtocol.FocusConfiguration"],
        title: { key: "Log a payment" },
        descriptionMetadata: { descriptionText: { key: description } },
      },
    },
  };
}

describe("texts of the App Intents", () => {
  it.each([
    "Adds what you paid with Apple Pay.",
    "apple.intents.pay.description",
    "Works with Siri.",
    "Runs on your iPhone.",
    "Opens the Mac app.",
  ])("refuses %s", (text) => {
    expect(refusedTexts(action(text))).toEqual([text]);
  });

  it("accepts texts without a product, and identifiers of the system", () => {
    expect(refusedTexts(action("Adds a payment with one tap."))).toEqual([]);
    expect(refusedTexts(action("Runs a macro on this machine."))).toEqual([]);
  });
});

describe("processing of an upload", () => {
  const target = { bundleId: "com.example.app", version: "1.2.0", build: "7" };

  function upload(state: string, createdDate: string, errors: object[] = []) {
    return { attributes: { createdDate, state: { state, errors } } };
  }

  function run(answers: (object[] | Error)[], timeout?: number) {
    const requests: string[] = [];
    const waits: number[] = [];
    const asc = async (_: string, endpoint: string) => {
      const url = new URL(endpoint, "https://example.com");
      if (url.pathname === "/v1/apps") {
        return {
          data: [
            { id: "A2", attributes: { bundleId: "com.example.app.more" } },
            { id: "A1", attributes: { bundleId: "com.example.app" } },
          ],
        };
      }
      requests.push(url.pathname + decodeURIComponent(url.search));
      const answer = answers.length > 1 ? answers.shift()! : answers[0];
      if (answer instanceof Error) throw answer;
      return { data: answer };
    };
    const result = waitForUpload(asc, {
      ...target,
      timeout,
      wait: async (ms: number) => void waits.push(ms),
      log: () => {},
    });
    return { result, requests, waits };
  }

  it("waits until the build is complete", async () => {
    const { result, requests, waits } = run([
      [],
      [upload("PROCESSING", "2030-01-01T00:00:00Z")],
      [upload("COMPLETE", "2030-01-01T00:00:00Z")],
    ]);
    expect(await result).toMatchObject({ complete: true, errors: [] });
    expect(waits).toHaveLength(2);
    expect(requests[0]).toBe(
      "/v1/apps/A1/buildUploads?filter[cfBundleShortVersionString]=1.2.0&filter[cfBundleVersion]=7&filter[platform]=IOS&limit=200",
    );
  });

  it("returns the errors of a refused build", async () => {
    const errors = [{ code: "90626", description: "Invalid Siri Support" }];
    const { result } = run([
      [upload("FAILED", "2030-01-01T00:00:00Z", errors)],
    ]);
    expect(await result).toMatchObject({ complete: false, errors });
  });

  it("looks at the newest upload of a build number used twice", async () => {
    const { result } = run([
      [
        upload("FAILED", "2030-01-01T00:00:00Z"),
        upload("COMPLETE", "2030-01-02T00:00:00Z"),
      ],
    ]);
    expect(await result).toMatchObject({ complete: true });
  });

  it("goes on when App Store Connect does not answer once", async () => {
    const { result } = run([
      new AscError("GET", "/v1/apps", 503, ""),
      new TypeError("fetch failed"),
      [upload("COMPLETE", "2030-01-01T00:00:00Z")],
    ]);
    expect(await result).toMatchObject({ complete: true });
  });

  it("stops when the key is refused", async () => {
    const { result } = run([new AscError("GET", "/v1/apps", 403, "")]);
    await expect(result).rejects.toThrow("403");
  });

  it("gives up after the timeout", async () => {
    const { result, waits } = run(
      [[upload("PROCESSING", "2030-01-01T00:00:00Z")]],
      60_000,
    );
    await expect(result).rejects.toThrow("has not finished processing");
    expect(waits).toHaveLength(2);
  });
});
