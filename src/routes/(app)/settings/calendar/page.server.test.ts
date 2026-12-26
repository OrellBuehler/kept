import { describe, expect, it } from "vitest";
import {
  listCalendarLinks,
  verifyCalendarToken,
} from "$lib/server/calendar/links";
import { createTestUser, type TestUser } from "$lib/testing/auth";
import { useTestDB } from "$lib/testing/db";
import { createTestEvent, outcome } from "$lib/testing/event";
import { actions, load } from "./+page.server";

useTestDB();

function act(
  name: keyof typeof actions,
  user: TestUser | null,
  form: Record<string, string>,
) {
  const fn = actions[name] as (e: never) => unknown;
  return outcome(() =>
    fn(
      createTestEvent({
        user,
        form,
        url: "https://kept.test/settings/calendar",
      }) as never,
    ),
  );
}

async function loaded(user: TestUser) {
  const r = await outcome(() => load(createTestEvent({ user }) as never));
  return (r as { value: { links: { id: string }[]; max: number } }).value;
}

describe("settings/calendar", () => {
  it("returns the address once and lists the link without any secret", async () => {
    const u = await createTestUser();
    const r = await act("create", u, { name: "Phone" });
    expect(r).toMatchObject({
      type: "return",
      value: { success: true, action: "create" },
    });
    const { url } = (r as { value: { url: string } }).value;
    const token = /^https:\/\/kept\.test\/calendar\/([\w-]{43})\.ics$/.exec(
      url,
    )![1]!;
    expect(await verifyCalendarToken(token)).toMatchObject({
      userId: u.id,
      showAmounts: false,
    });
    const data = await loaded(u);
    expect(data.max).toBe(10);
    expect(Object.keys(data.links[0]!).sort()).toEqual([
      "createdAt",
      "id",
      "lastUsedAt",
      "name",
      "showAmounts",
    ]);
    expect(JSON.stringify(data)).not.toContain(token);
  });

  it("says when only the own network can load the address", async () => {
    const u = await createTestUser();
    for (const [origin, localOnly] of [
      ["https://kept.test", false],
      ["http://localhost:3000", true],
      ["http://192.168.1.5", true],
      ["http://nas:3000", true],
      ["http://nas.local", true],
    ] as const) {
      const r = await outcome(() =>
        actions.create!(
          createTestEvent({
            user: u,
            form: { name: "Phone" },
            url: `${origin}/settings/calendar`,
          }) as never,
        ),
      );
      const { id } = (await listCalendarLinks(u.id))[0]!;
      expect(r).toMatchObject({ value: { localOnly } });
      expect((r as { value: { id: string } }).value.id).toBeTruthy();
      await act("remove", u, { id });
    }
  });

  it("validates the name", async () => {
    const u = await createTestUser();
    for (const name of ["", "  ", "x".repeat(65)]) {
      expect(await act("create", u, { name })).toMatchObject({
        type: "fail",
        status: 400,
        data: { errors: { name: [expect.any(String)] } },
      });
    }
    expect(await listCalendarLinks(u.id)).toEqual([]);
  });

  it("updates and removes a link", async () => {
    const u = await createTestUser();
    await act("create", u, { name: "Phone" });
    const [{ id }] = await listCalendarLinks(u.id);
    await act("update", u, { id: id!, name: "Tablet", showAmounts: "on" });
    expect((await listCalendarLinks(u.id))[0]).toMatchObject({
      name: "Tablet",
      showAmounts: true,
    });
    expect(await act("remove", u, { id: id! })).toMatchObject({
      value: { success: true, action: "remove" },
    });
    expect(await listCalendarLinks(u.id)).toEqual([]);
  });

  it("hides another user's links", async () => {
    const a = await createTestUser();
    const b = await createTestUser();
    await act("create", a, { name: "Phone" });
    const [{ id }] = await listCalendarLinks(a.id);
    expect((await loaded(b)).links).toEqual([]);
    for (const [name, form] of [
      ["update", { id: id!, name: "x" }],
      ["remove", { id: id! }],
    ] as const) {
      expect(await act(name, b, form)).toEqual({ type: "error", status: 404 });
    }
    expect(await listCalendarLinks(a.id)).toHaveLength(1);
  });
});
