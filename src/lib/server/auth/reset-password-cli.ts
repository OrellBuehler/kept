// For the only administrator who is locked out. Run on the server (see README);
// the Dockerfile bundles it to build/reset-password.js.
import { existsSync } from "node:fs";
import { createInterface } from "node:readline/promises";
import { Writable } from "node:stream";
import { closeDatabase, getDB } from "$lib/server/db";
import { readDatabaseConfig } from "$lib/server/db/config";
import { describeError } from "$lib/server/errors";
import { findUserToReset, resetPasswordFromServer } from "./password-reset";
import { passwordSchema } from "./schemas";
import { hasSecondFactor } from "./two-factor";

class Refused extends Error {}

async function askTwice(): Promise<string> {
  const silent = new Writable({ write: (_chunk, _encoding, done) => done() });
  const terminal = createInterface({
    input: process.stdin,
    output: silent,
    terminal: true,
  });
  terminal.on("SIGINT", () => {
    process.stdout.write("\n");
    process.exit(130);
  });
  const ask = async (label: string) => {
    process.stdout.write(label);
    const answer = await terminal.question("");
    process.stdout.write("\n");
    return answer;
  };
  try {
    const password = await ask("New password: ");
    const parsed = passwordSchema.safeParse(password);
    if (!parsed.success) throw new Refused(parsed.error.issues[0].message);
    if ((await ask("Repeat it: ")) !== password) {
      throw new Refused("The two passwords are not the same.");
    }
    return password;
  } finally {
    terminal.close();
  }
}

async function run(args: string[]): Promise<void> {
  if (args.length !== 1) {
    throw new Refused(
      "Usage: reset-password <username>\nThe password is asked for; do not pass it as an argument.",
    );
  }
  if (!process.stdin.isTTY) {
    throw new Refused(
      "This needs a terminal to read the password (with Docker: docker exec -it).",
    );
  }
  const config = readDatabaseConfig();
  if (config.kind === "sqlite" && !existsSync(config.path)) {
    throw new Refused(
      `No database at ${config.path}. Set DATABASE_PATH to the one Kept uses.`,
    );
  }
  const user = await findUserToReset(args[0]);
  if (!user) throw new Refused("There is no user with that name.");
  await resetPasswordFromServer(user.username, await askTwice());
  console.log(
    `Password changed for ${user.username}. They are signed out on every device.`,
  );
  if (await hasSecondFactor(user.id)) {
    console.log("Two-step verification stays on for this account.");
  }
}

try {
  await run(process.argv.slice(2));
  await closeDatabase(getDB());
  process.exit(0);
} catch (err) {
  // Database errors carry the bound values: only their description is printed.
  if (err instanceof Refused) console.error(err.message);
  else if (err instanceof Error && err.name === "AbortError") {
    console.error("\nCancelled, nothing changed.");
  } else console.error(describeError(err));
  process.exit(1);
}
