import { render } from "svelte/server";
import { describe, expect, it } from "vitest";
import Page from "./+page.svelte";

describe("reports page view", () => {
  it("links to the integration settings it names", () => {
    const { body } = render(Page, {
      props: {
        data: { today: "2026-10-15", hasShared: false, accounts: [] } as never,
        params: {},
        form: null,
      },
    });
    expect(body).toContain('href="/settings/paperless"');
    expect(body).not.toContain('href="/settings/account"');
  });
});
