import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { beforeAll, describe, expect, it } from "vitest";
import { matchRoute } from "$lib/server/app-api/bridge";
import {
  formatTypes,
  handlersBelow,
  parseTypes,
  readApiTypes,
  typeProblems,
  type ApiTypes,
} from "$lib/testing/app-types";
import requests from "$lib/testing/fixtures/app-compat/requests.json";
import pkg from "../../../../../package.json";
import { endpoints, pages } from "./registry";

/*
 * An app that is installed keeps working after the server was updated. What the
 * last released version answered and what its apps send is recorded in
 * src/lib/testing/fixtures/app-compat/ (see the README there). This file checks
 * the answers against it, requests.test.ts sends the requests.
 */

const FILE = "src/lib/testing/fixtures/app-compat/released.txt";
const REQUESTS = "src/lib/testing/fixtures/app-compat/requests.json";
const RECORD = process.env.RECORD_APP_RELEASE === "1";
const RECORD_HINT =
  "RECORD_APP_RELEASE=1 bun run test src/routes/api/app/v1/compat.test.ts";
const REQUEST = "request ";

const requestLines = requests.map(
  ({ edits, ...sent }) =>
    REQUEST + JSON.stringify({ ...sent, edits: edits?.entity }),
);

interface Release {
  version: string;
  types: ApiTypes;
  requests: string[];
}

function readRelease(): Release {
  const [header, ...lines] = readFileSync(FILE, "utf8").trimEnd().split("\n");
  return {
    version: header!.replace("Kept ", ""),
    types: parseTypes(lines.filter((l) => !l.startsWith(REQUEST))),
    requests: lines.filter((l) => l.startsWith(REQUEST)),
  };
}

function currentTypes(): ApiTypes {
  const here = "src/routes/api/app/v1";
  return readApiTypes(resolve("."), [
    ...pages.map((p) => ({
      api: `pages/${p.api}`,
      file: `src/routes${p.routeId}/+page.server.ts`,
      kind: "page" as const,
    })),
    ...endpoints.map((e) => ({
      api: `endpoints/${e.api}`,
      file: `src/routes${e.routeId}/+server.ts`,
      kind: "handler" as const,
    })),
    ...handlersBelow(resolve(here))
      .filter((path) => !path.includes("[..."))
      .map((path) => ({
        api: path,
        file: `${here}/${path}/+server.ts`,
        kind: "handler" as const,
      })),
  ]);
}

const changed = (release: Release, now: ApiTypes): string[] => [
  ...typeProblems(release.types, now),
  ...release.requests
    .filter((line) => !requestLines.includes(line))
    .map((line) => `requests.json no longer has: ${line}`),
];

/** The app sources as one text: an action the apps use is in there in quotes. */
function appSources(): string {
  return ["androidApp/src/androidMain", "shared/src/commonMain", "iosApp/Kept"]
    .flatMap((folder) =>
      readdirSync(join("mobile", folder), {
        withFileTypes: true,
        recursive: true,
      }),
    )
    .filter((e) => e.isFile() && /\.(kt|swift)$/.test(e.name))
    .map((e) => readFileSync(join(e.parentPath, e.name), "utf8"))
    .join("\n");
}

describe("released apps", () => {
  let now: ApiTypes;
  beforeAll(() => {
    now = currentTypes();
  }, 120_000);

  it("can still read every page, action and endpoint", () => {
    const problems = existsSync(FILE) ? changed(readRelease(), now) : [];
    expect(
      problems,
      "Installed apps were built against these fields and send these requests. Add a new field next to the old one instead.",
    ).toEqual([]);
    if (RECORD) {
      const lines = [
        `Kept ${pkg.version}`,
        ...formatTypes(now),
        ...requestLines,
      ];
      writeFileSync(FILE, `${lines.join("\n")}\n`);
    }
  });

  it("are covered up to the current version", () => {
    expect(
      readRelease().version,
      `${FILE} is from an older version. Record what this release promises: ${RECORD_HINT}`,
    ).toBe(pkg.version);
  });

  it("have a replayed request for every action they use", () => {
    const sources = appSources();
    const used = [...now.keys()].filter((path) => {
      const action = /^\S+\?(\w+)$/.exec(path)?.[1];
      return action !== undefined && sources.includes(`"${action}"`);
    });
    const actionsOf = (sent: { request: string }[]) =>
      sent.flatMap(({ request }) => {
        const [, path, action] =
          /^POST pages\/([^?]+)\?_action=(\w+)/.exec(request) ?? [];
        if (!path) return [];
        return [`pages/${matchRoute(pages, path)?.route.api}?${action}`];
      });
    const requested = actionsOf(requests);
    const edited = actionsOf(requests.filter((r) => "edits" in r));

    expect(used.length).toBeGreaterThan(80);
    expect(
      used.filter((path) => !requested.includes(path)),
      `Add what the apps send to ${REQUESTS}`,
    ).toEqual([]);
    expect(
      used.filter((p) => /\?(update|edit)/.test(p) && !edited.includes(p)),
      `Say in ${REQUESTS} what the form edits, so that a field it does not know keeps its value`,
    ).toEqual([]);
  });
});

describe("typeProblems", () => {
  const problems = (released: string[], now: string[]) =>
    typeProblems(parseTypes(released), parseTypes(now));

  it("accepts new fields and values that are no longer null or missing", () => {
    expect(
      problems(
        ["pages/x: object", "pages/x a: absent | null | string"],
        ["pages/x: object", "pages/x a: string", "pages/x b: null | number"],
      ),
    ).toEqual([]);
  });

  it("refuses a field that became nullable, optional or another type", () => {
    expect(
      problems(
        ["p a: string", "p b: string", "p c: number"],
        ["p a: null | string", "p b: absent | string", "p c: string"],
      ),
    ).toEqual([
      "p a was string and can now be null",
      "p b was string and can now be absent",
      "p c was number and can now be string",
    ]);
  });

  it("names a removed field once, without what was inside", () => {
    expect(
      problems(
        ["p: object", "p a: array", "p a[]: object", "p a[].id: string"],
        ["p: object"],
      ),
    ).toEqual(["p a was removed"]);
  });

  it("refuses a removed page or action, but not a new answer of an action that had none", () => {
    expect(
      problems(
        ["p?old: object", "p?old a: string", "p?go: "],
        ["p?go: object"],
      ),
    ).toEqual(["p?old was removed"]);
  });
});

describe("readApiTypes", () => {
  const read = (source: string, kind: "page" | "handler" = "page") => {
    const dir = mkdtempSync(join(tmpdir(), "kept-app-types-"));
    try {
      mkdirSync(join(dir, "src"));
      writeFileSync(
        join(dir, "tsconfig.json"),
        '{ "compilerOptions": { "strict": true, "types": [] }, "include": ["src"] }',
      );
      writeFileSync(join(dir, "src/page.ts"), source);
      return formatTypes(
        readApiTypes(dir, [{ api: "p", file: "src/page.ts", kind }]),
      );
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  };

  it("reads what a load returns as JSON", () => {
    expect(
      read(`
        type Minor = number & { readonly brand: unique symbol };
        interface Row { at: Date; amount: Minor | null; kind: "a" | "b"; note?: string }
        type Load = (event: never) => unknown;
        export const load: Load = async () => ({
          rows: [] as Row[],
          byId: {} as Record<string, Row["amount"]>,
          open: true,
        });`),
    ).toEqual([
      "p: object",
      "p byId: object",
      "p byId.*: null | number",
      "p open: boolean",
      "p rows: array",
      "p rows[]: object",
      "p rows[].amount: null | number",
      "p rows[].at: string",
      "p rows[].kind: string",
      "p rows[].note: absent | string",
    ]);
  });

  it("merges the alternatives of an action and reads the errors of its failures", () => {
    expect(
      read(`
        class ActionFailure<T> { constructor(readonly data: T) {} }
        const more = (): boolean => true;
        export const actions = {
          save: async () => {
            if (more()) {
              const errors: Record<string, string[]> = {};
              return new ActionFailure({ errors, values: { id: "" } });
            }
            if (more()) return { id: "a", total: 1 };
            return { id: "b" };
          },
          go: async (): Promise<never> => { throw new Error("redirect"); },
        };`),
    ).toEqual([
      "p?save: object",
      "p?save id: string",
      "p?save total: absent | number",
      "p?save/refused errors: object",
      "p?save/refused errors.*: array",
      "p?save/refused errors.*[]: string",
      "p?go: ",
    ]);
  });

  it("reads every answer of a handler", () => {
    expect(
      read(
        `
        const json = (body: unknown, init?: object) => [body, init];
        export const GET = (n: number) =>
          n > 1 ? json({ error: "no" }, { status: 400 }) : json({ ok: n });`,
        "handler",
      ),
    ).toEqual([
      "p: object",
      "p error: absent | string",
      "p ok: absent | number",
    ]);
  });

  it("refuses a page it cannot check", () => {
    expect(() =>
      read(`export const load = () => ({ a: JSON.parse("1") });`),
    ).toThrow("p a has no type the app API can be checked by");
  });
});
