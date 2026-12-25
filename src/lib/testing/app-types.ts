import { existsSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";
import ts from "typescript";

/*
 * The JSON types of the app API, read from the source with the TypeScript
 * compiler: what every bridged `load`, every form action (also the errors of a
 * refused form) and every JSON handler can answer. A capture of real data only
 * shows the values a dataset happens to have; the types also show a field that
 * became nullable or optional, which stops an iPhone app that was built
 * without that case.
 */

export interface ApiSource {
  /** Path under `/api/app/v1/`. */
  api: string;
  /** Source file, relative to the repository root. */
  file: string;
  kind: "page" | "handler";
}

/** JSON type names per path; `absent` marks a field that can be missing. */
export type ApiTypes = Map<string, string[]>;

const F = ts.TypeFlags;

class Reader {
  readonly out: ApiTypes = new Map();
  /** What `fail()` is called with. */
  readonly refused: ts.Type[] = [];

  constructor(
    private readonly checker: ts.TypeChecker,
    private readonly at: ts.SourceFile,
  ) {}

  private args(type: ts.Type): readonly ts.Type[] {
    return this.checker.getTypeArguments(type as ts.TypeReference);
  }

  /** `types` are the alternatives of one value: they are merged into one line per path. */
  read(path: string, types: readonly ts.Type[], parents: ts.Type[] = []): void {
    const names = new Set<string>();
    const objects: ts.Type[] = [];
    const elements: ts.Type[] = [];

    const add = (t: ts.Type): void => {
      if (t.isUnion()) return t.types.forEach(add);
      if (t.flags & F.Never) return;
      if (t.flags & (F.Any | F.Unknown)) {
        throw new Error(
          `${path} has no type the app API can be checked by (any or unknown). Give it one, or run \`bunx svelte-kit sync\` when the route is new.`,
        );
      }
      if (t.flags & F.Null) names.add("null");
      else if (t.flags & (F.Undefined | F.Void)) names.add("absent");
      else if (t.flags & (F.StringLike | F.BigIntLike)) names.add("string");
      else if (t.flags & F.NumberLike) names.add("number");
      else if (t.flags & F.BooleanLike) names.add("boolean");
      // A branded primitive, such as Minor.
      else if (
        t.isIntersection() &&
        t.types.some((x) => x.flags & F.NumberLike)
      )
        names.add("number");
      else if (
        t.isIntersection() &&
        t.types.some((x) => x.flags & F.StringLike)
      )
        names.add("string");
      else if (this.checker.isArrayType(t) || this.checker.isTupleType(t)) {
        names.add("array");
        elements.push(...this.args(t));
      } else {
        const name = t.symbol?.name;
        if (name === "Date") names.add("string");
        else if (name === "Promise") this.args(t).forEach(add);
        else if (name === "ActionFailure") this.refused.push(...this.args(t));
        else if (name === "Set") {
          names.add("array");
          elements.push(...this.args(t));
        } else {
          names.add("object");
          objects.push(t);
        }
      }
    };
    types.forEach(add);

    this.out.set(path, [...names].sort());
    if (objects.some((o) => parents.includes(o))) return;
    const inside = [...parents, ...objects];
    if (elements.length > 0) this.read(`${path}[]`, elements, inside);

    const fields = new Map<string, { types: ts.Type[]; always: number }>();
    const field = (name: string, type: ts.Type, always: boolean) => {
      const f = fields.get(name) ?? { types: [], always: 0 };
      f.types.push(type);
      if (always) f.always++;
      fields.set(name, f);
    };
    for (const o of objects) {
      if (o.symbol?.name === "Map") field("*", this.args(o)[1]!, true);
      const index = this.checker.getIndexTypeOfType(o, ts.IndexKind.String);
      if (index) field("*", index, true);
      for (const p of this.checker.getPropertiesOfType(o)) {
        if (o.symbol?.name === "Map") break;
        field(
          p.name,
          this.checker.getTypeOfSymbolAtLocation(p, this.at),
          !(p.flags & ts.SymbolFlags.Optional),
        );
      }
    }
    const sorted = [...fields].sort(([a], [b]) => (a < b ? -1 : 1));
    for (const [name, f] of sorted) {
      const child = path.includes(" ") ? `${path}.${name}` : `${path} ${name}`;
      this.read(child, f.types, inside);
      const found = this.out.get(child)!;
      if (
        name !== "*" &&
        f.always < objects.length &&
        !found.includes("absent")
      ) {
        this.out.set(child, ["absent", ...found].sort());
      }
    }
  }
}

function exported(file: ts.SourceFile, name: string): ts.Expression | null {
  for (const statement of file.statements) {
    if (!ts.isVariableStatement(statement)) continue;
    for (const d of statement.declarationList.declarations) {
      if (ts.isIdentifier(d.name) && d.name.text === name && d.initializer) {
        return d.initializer;
      }
    }
  }
  return null;
}

/** The first argument of every `json(…)` in a handler file. */
function jsonBodies(file: ts.SourceFile): ts.Expression[] {
  const bodies: ts.Expression[] = [];
  const visit = (node: ts.Node): void => {
    if (
      ts.isCallExpression(node) &&
      ts.isIdentifier(node.expression) &&
      node.expression.text === "json" &&
      node.arguments[0]
    ) {
      bodies.push(node.arguments[0]);
    }
    ts.forEachChild(node, visit);
  };
  visit(file);
  return bodies;
}

export function readApiTypes(
  root: string,
  sources: readonly ApiSource[],
): ApiTypes {
  const config = ts.getParsedCommandLineOfConfigFile(
    join(root, "tsconfig.json"),
    {},
    {
      ...ts.sys,
      onUnRecoverableConfigFileDiagnostic: (d) => {
        throw new Error(ts.flattenDiagnosticMessageText(d.messageText, "\n"));
      },
    },
  );
  if (!config) throw new Error("tsconfig.json could not be read");
  const files = sources.map((s) => resolve(root, s.file));
  const program = ts.createProgram(
    [...files, ...config.fileNames.filter((f) => f.endsWith(".d.ts"))],
    { ...config.options, noEmit: true },
  );
  const checker = program.getTypeChecker();

  const out: ApiTypes = new Map();
  for (const [i, source] of sources.entries()) {
    const file = program.getSourceFile(files[i]!);
    if (!file) throw new Error(`${source.file} does not exist`);
    const reader = new Reader(checker, file);
    // The initializer, not the variable: `PageServerLoad` and `Actions` hide what is returned.
    const returned = (type: ts.Type): ts.Type[] =>
      type.getCallSignatures().map((s) => s.getReturnType());

    if (source.kind === "handler") {
      const bodies = jsonBodies(file).map((b) => checker.getTypeAtLocation(b));
      if (bodies.length > 0) reader.read(source.api, bodies);
    } else {
      const load = exported(file, "load");
      if (load) {
        reader.read(source.api, returned(checker.getTypeAtLocation(load)));
      }
      const actions = exported(file, "actions");
      if (actions) {
        const type = checker.getTypeAtLocation(actions);
        for (const action of checker.getPropertiesOfType(type)) {
          const path = `${source.api}?${action.name}`;
          reader.refused.length = 0;
          reader.read(
            path,
            returned(checker.getTypeOfSymbolAtLocation(action, file)),
          );
          // The apps show the errors of a refused form and ignore the values it echoes.
          const errors = reader.refused.flatMap(
            (data) => data.getProperty("errors") ?? [],
          );
          if (errors.length > 0) {
            reader.read(
              `${path}/refused errors`,
              errors.map((e) => checker.getTypeOfSymbolAtLocation(e, file)),
            );
          }
        }
      }
    }
    for (const [path, names] of reader.out) out.set(path, names);
  }
  return out;
}

/** The `+server.ts` files below a route folder, as paths relative to it. */
export function handlersBelow(folder: string): string[] {
  return readdirSync(folder, { withFileTypes: true, recursive: true })
    .filter((e) => e.isDirectory())
    .map((e) => join(e.parentPath, e.name).slice(folder.length + 1))
    .filter((dir) => existsSync(join(folder, dir, "+server.ts")))
    .sort();
}

export const formatTypes = (types: ApiTypes): string[] =>
  [...types].map(([path, names]) => `${path}: ${names.join(" | ")}`);

export function parseTypes(lines: readonly string[]): ApiTypes {
  return new Map(
    lines.map((line) => {
      const at = line.lastIndexOf(":");
      const names = line.slice(at + 1).trim();
      return [line.slice(0, at), names === "" ? [] : names.split(" | ")];
    }),
  );
}

/**
 * What an app built against `released` can no longer read in `now`. A new field
 * is fine, and so is a value that is no longer null or missing.
 */
export function typeProblems(released: ApiTypes, now: ApiTypes): string[] {
  const problems: string[] = [];
  const gone: string[] = [];
  for (const [path, before] of released) {
    if (gone.some((g) => path.startsWith(g))) continue;
    const after = now.get(path);
    if (!after) {
      problems.push(`${path} was removed`);
      gone.push(`${path}.`, `${path}[]`, `${path} `);
      continue;
    }
    // Nothing was ever answered here, so no app reads it.
    if (before.length === 0) continue;
    const added = after.filter((name) => !before.includes(name));
    if (added.length > 0) {
      problems.push(
        `${path} was ${before.join(" | ")} and can now be ${added.join(" | ")}`,
      );
    }
  }
  return problems;
}
