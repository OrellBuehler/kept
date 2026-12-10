import { describe, expect, it } from "vitest";
import {
  API_SCOPES,
  HIDDEN_FIELDS,
  HIDDEN_FIELD_LABELS,
  SCOPE_CONFLICTS,
  scopeConflicts,
  type ApiScope,
  type HiddenField,
} from "./api-tokens";

const none = { categoryIds: null, accountIds: null };

describe("scopeConflicts with hidden fields", () => {
  it("is empty when nothing is hidden, whatever the permissions", () => {
    expect(scopeConflicts(API_SCOPES, none)).toEqual([]);
    expect(scopeConflicts(API_SCOPES, { ...none, hiddenFields: [] })).toEqual(
      [],
    );
    expect(scopeConflicts(API_SCOPES, { ...none, hiddenFields: null })).toEqual(
      [],
    );
  });

  it("names the permission and the reason in plain words", () => {
    expect(
      scopeConflicts(["balances:read"], { ...none, hiddenFields: ["amounts"] }),
    ).toEqual([
      {
        scope: "balances:read",
        message:
          "A token that must not see amounts cannot read balances: balances are amounts.",
      },
    ]);
  });

  it("keeps the wording for account and category restrictions", () => {
    expect(
      scopeConflicts(["balances:read"], { ...none, categoryIds: ["c"] }),
    ).toEqual([
      {
        scope: "balances:read",
        message:
          "A token limited to categories cannot read balances: balances are not split by category.",
      },
    ]);
  });

  it("reports each clash once per permission and group, and combines restrictions with groups", () => {
    const out = scopeConflicts(["recurring:read"], {
      categoryIds: ["c"],
      accountIds: ["a"],
      hiddenFields: ["amounts", "counterparties", "descriptions"],
    });
    expect(out).toHaveLength(5);
    expect(new Set(out.map((c) => c.message)).size).toBe(5);
  });

  it("only flags the permissions that cannot work without the group", () => {
    const hide = (field: HiddenField, scopes: readonly ApiScope[]) =>
      scopeConflicts(scopes, { ...none, hiddenFields: [field] }).map(
        (c) => c.scope,
      );
    expect(hide("amounts", API_SCOPES).sort()).toEqual(
      [
        "recurring:read",
        "balances:read",
        "budgets:read",
        "forecast:read",
        "investments:read",
        "pillar3a:read",
        "taxes:read",
        "bills:write",
        "matches:write",
        "categories:write",
      ].sort(),
    );
    expect(hide("notes", API_SCOPES).sort()).toEqual(
      ["bills:write", "transactions:write"].sort(),
    );
    expect(hide("account_numbers", API_SCOPES).sort()).toEqual(
      ["bills:write", "matches:write", "categories:write"].sort(),
    );
    expect(hide("counterparties", API_SCOPES).sort()).toEqual(
      ["recurring:read", "bills:write", "categories:write"].sort(),
    );
    expect(hide("descriptions", API_SCOPES).sort()).toEqual(
      ["recurring:read", "bills:write", "categories:write"].sort(),
    );
    // Reading bills, payments, accounts, categories and the change log works with any group hidden.
    for (const scope of [
      "bills:read",
      "transactions:read",
      "accounts:read",
      "categories:read",
      "changes:read",
      "changes:revert",
      "links:write",
    ] as const) {
      expect(
        scopeConflicts([scope], { ...none, hiddenFields: [...HIDDEN_FIELDS] }),
      ).toEqual([]);
    }
  });

  it("explains every group, and every reason in the table belongs to a known group or restriction", () => {
    for (const field of HIDDEN_FIELDS) {
      expect(HIDDEN_FIELD_LABELS[field].title).not.toBe("");
      expect(HIDDEN_FIELD_LABELS[field].explanation).toMatch(/\.$/);
    }
    const kinds = new Set<string>([
      "what",
      "categories",
      "accounts",
      ...HIDDEN_FIELDS,
    ]);
    for (const conflict of Object.values(SCOPE_CONFLICTS)) {
      for (const key of Object.keys(conflict!))
        expect(kinds.has(key)).toBe(true);
    }
  });
});
