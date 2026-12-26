/**
 * Writes what the web app and the apps can call (`server/cmd/kept/routes.json`): pages with their
 * loads and actions, endpoints with their methods. A test holds the Go server to the list.
 *
 *   bun run server:schema
 */
import { Glob } from "bun";
import { format } from "prettier";
import ts from "typescript";
import * as registry from "../../src/routes/api/app/v1/registry";

const root = new URL("../../src/routes/", import.meta.url).pathname;
const app = (list: readonly { api: string; routeId: string }[]) =>
  new Map(list.map((r) => [r.routeId.slice(1), r.api]));
const appPages = app(registry.pages);
const appEndpoints = app(registry.endpoints);

/** The exported names of a module with the object they hold, if it is one. */
function exportsOf(file: string, code: string) {
  const out = new Map<string, ts.Expression | undefined>();
  const source = ts.createSourceFile(file, code, ts.ScriptTarget.Latest);
  for (const s of source.statements) {
    if (ts.isExportDeclaration(s)) {
      throw new Error(`${file}: re-exports are not handled`);
    }
    if (
      !ts.canHaveModifiers(s) ||
      !ts.getModifiers(s)?.some((m) => m.kind === ts.SyntaxKind.ExportKeyword)
    ) {
      continue;
    }
    if (ts.isVariableStatement(s)) {
      for (const d of s.declarationList.declarations) {
        out.set((d.name as ts.Identifier).text, d.initializer);
      }
    } else if (ts.isFunctionDeclaration(s)) out.set(s.name!.text, undefined);
  }
  return out;
}

function actionNames(file: string, value: ts.Expression): string[] {
  while (ts.isSatisfiesExpression(value) || ts.isAsExpression(value)) {
    value = value.expression;
  }
  if (!ts.isObjectLiteralExpression(value)) {
    throw new Error(`${file}: actions is not an object`);
  }
  return value.properties.map((p) => {
    if (!p.name || !(ts.isIdentifier(p.name) || ts.isStringLiteral(p.name))) {
      throw new Error(`${file}: an action without a plain name`);
    }
    return p.name.text;
  });
}

const pages: Record<string, unknown> = {};
const endpoints: Record<string, unknown> = {};
const files = [
  ...new Glob("**/+{page.server,server}.ts").scanSync({ cwd: root, dot: true }),
];
for (const file of files.sort()) {
  const names = exportsOf(file, await Bun.file(root + file).text());
  const route = file.replace(/(^|\/)\+[^/]*$/, "");
  if (file.endsWith("+server.ts")) {
    const methods = names.has("fallback")
      ? ["DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"]
      : [...names.keys()].filter((n) => /^[A-Z]+$/.test(n));
    endpoints[route] = {
      app: appEndpoints.get(route) ?? "",
      methods: methods.sort(),
    };
  } else {
    const actions = names.get("actions");
    pages[route] = {
      app: appPages.get(route) ?? "",
      load: names.has("load"),
      actions: actions ? actionNames(file, actions).sort() : [],
    };
  }
}
await Bun.write(
  new URL("../cmd/kept/routes.json", import.meta.url),
  await format(JSON.stringify({ pages, endpoints }), { parser: "json" }),
);
