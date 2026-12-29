/** Prints recorded calls: `bun parity/peek.ts "<name or glob>" [count] [full]`. Without a match it lists similar names. */
import { Database } from "bun:sqlite";
// The first Go test that replays recorded calls unpacks it.
const db = new Database(import.meta.dir + "/recording.db", { readonly: true });
const [name = "*", count = "2", full] = process.argv.slice(2);
const rows = db
  .query(
    "SELECT name, id, body FROM cases WHERE name = ? OR name GLOB ? LIMIT ?",
  )
  .all(name, name.replaceAll("[", "[[]"), Number(count)) as {
  name: string;
  id: string;
  body: string;
}[];
if (rows.length === 0 || count === "0") {
  const like = db
    .query(
      "SELECT name, count(*) n FROM cases WHERE name LIKE ? GROUP BY name ORDER BY name",
    )
    .all(`%${name.replaceAll("*", "%")}%`) as { name: string; n: number }[];
  for (const r of like) console.log(`${String(r.n).padStart(5)}  ${r.name}`);
}
for (const r of rows) {
  const c = JSON.parse(r.body);
  const cut = (v: unknown) => {
    const s = JSON.stringify(v, null, 1) ?? "undefined";
    return full || s.length < 4000 ? s : s.slice(0, 4000) + " …";
  };
  console.log(
    `=== ${r.name}\n    id ${r.id}\n    ${c.file} > ${c.test}\nargs ${cut(c.args)}\noutcome ${cut(c.outcome)}`,
  );
}
