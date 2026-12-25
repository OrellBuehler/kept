import { describe, expect, it } from "vitest";
import { API_SCOPES, type ApiScope } from "$lib/api-tokens";
import { listUsers } from "$lib/server/auth/users";
import { createTestUser } from "$lib/testing/auth";
import { endpoints, pages } from "./api/app/v1/registry";
import { useTestDB } from "$lib/testing/db";
import {
  createTestEvent,
  outcome,
  type TestEventOptions,
} from "$lib/testing/event";

const ev = (opts?: TestEventOptions) => createTestEvent(opts) as never;

/**
 * Authorization matrix for every server route file.
 *
 * Adding a route file (+page.server.ts, +layout.server.ts or +server.ts)
 * fails the inventory test below until it is listed here. For each entry:
 *
 *  - access "public"  : reachable without a session (list it deliberately;
 *                       its behaviour is tested in its own test file).
 *  - access "user"    : every handler must answer 401 without a user.
 *  - access "admin"   : additionally 403 for a member.
 *  - access "token"   : bearer-token routes under /api/external/v1/. A session
 *                       user is not enough (401), neither is a token without
 *                       the route's `scope` (403). The hook authenticates the
 *                       token; hooks.server.test.ts and the route tests cover that.
 *
 * `handlers` calls each load/action/endpoint with a fake event; add one per
 * exported handler. Routes that touch user-owned data must also get a
 * cross-user test (user A cannot read or modify user B's rows) in their own
 * test file, using createTestUser() for both users.
 */
interface Module {
  load: (event: never) => unknown;
  actions: Record<string, (event: never) => unknown>;
}
type Call = (mod: Module, event: never) => unknown;
interface Entry {
  access: "public" | "user" | "admin" | "token";
  /** For "token" routes: the scope every handler needs, or null for any valid token. */
  scope?: ApiScope | null;
  /** For "token" routes: the scope per handler when it differs from `scope`. */
  scopes?: Record<string, ApiScope>;
  handlers?: Record<string, Call>;
}

const matrix: Record<string, Entry> = {
  "/src/routes/api/health/+server.ts": { access: "public" },
  "/src/routes/calendar/[file]/+server.ts": { access: "public" },
  // The apps' API: a session token as bearer token (the hook), then the same
  // guards as the pages it bridges to. Sign-in and discovery are public.
  "/src/routes/api/app/v1/server/+server.ts": { access: "public" },
  "/src/routes/api/app/v1/auth/login/+server.ts": { access: "public" },
  "/src/routes/api/app/v1/auth/verify/+server.ts": { access: "public" },
  "/src/routes/api/app/v1/auth/browser/+server.ts": { access: "public" },
  "/src/routes/api/app/v1/auth/browser/token/+server.ts": {
    access: "public",
  },
  "/src/routes/api/app/v1/auth/logout/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/app/v1/session/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/app/v1/reminders/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/app/v1/pages/[...path]/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/app/v1/endpoints/[...path]/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/public/paperless/[token]/+server.ts": { access: "public" },
  "/src/routes/api/external/v1/me/+server.ts": {
    access: "token",
    scope: null,
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/bills/+server.ts": {
    access: "token",
    scope: "bills:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/bills/[id]/+server.ts": {
    access: "token",
    scope: "bills:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/bills/[id]/links/+server.ts": {
    access: "token",
    scope: "bills:read",
    scopes: { POST: "links:write" },
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/external/v1/transactions/+server.ts": {
    access: "token",
    scope: "transactions:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/transactions/[id]/+server.ts": {
    access: "token",
    scope: "transactions:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/transactions/[id]/links/+server.ts": {
    access: "token",
    scope: "transactions:read",
    scopes: { POST: "links:write" },
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/external/v1/categories/+server.ts": {
    access: "token",
    scope: "categories:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/payments/upcoming/+server.ts": {
    access: "token",
    scope: "forecast:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/recurring-series/+server.ts": {
    access: "token",
    scope: "recurring:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/accounts/+server.ts": {
    access: "token",
    scope: "accounts:read",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/external/v1/links/[linkId]/+server.ts": {
    access: "token",
    scope: "links:write",
    handlers: {
      DELETE: (m, e) =>
        (m as never as { DELETE: (e: never) => unknown }).DELETE(e),
    },
  },
  // The MCP server: bearer API tokens only (the hook builds the grant), tools carry their own scopes.
  "/src/routes/api/mcp/+server.ts": {
    access: "token",
    scope: null,
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
      DELETE: (m, e) =>
        (m as never as { DELETE: (e: never) => unknown }).DELETE(e),
    },
  },
  "/src/routes/api/external/v1/[...rest]/+server.ts": {
    access: "token",
    scope: null,
    handlers: {
      fallback: (m, e) =>
        (m as never as { fallback: (e: never) => unknown }).fallback(e),
    },
  },
  // OAuth for the MCP server. The endpoints a client calls itself (metadata, registration,
  // token, revocation) are public by design: they carry no session and are protected by what
  // the client must present (see src/lib/server/oauth). Consent needs the owner's session.
  "/src/routes/.well-known/oauth-protected-resource/+server.ts": {
    access: "public",
  },
  "/src/routes/.well-known/oauth-protected-resource/api/mcp/+server.ts": {
    access: "public",
  },
  "/src/routes/.well-known/oauth-authorization-server/+server.ts": {
    access: "public",
  },
  "/src/routes/oauth/register/+server.ts": { access: "public" },
  "/src/routes/oauth/token/+server.ts": { access: "public" },
  "/src/routes/oauth/revoke/+server.ts": { access: "public" },
  "/src/routes/oauth/authorize/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.approve": (m, e) => m.actions.approve(e),
      "actions.deny": (m, e) => m.actions.deny(e),
    },
  },
  "/src/routes/setup/+page.server.ts": { access: "public" },
  "/src/routes/login/+page.server.ts": { access: "public" },
  "/src/routes/logout/+page.server.ts": { access: "public" },
  "/src/routes/login/verify/+page.server.ts": { access: "public" },
  "/src/routes/login/app/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.default": (m, e) => m.actions.default(e),
    },
  },
  "/src/routes/api/auth/passkey/login/options/+server.ts": {
    access: "public",
  },
  "/src/routes/api/auth/passkey/login/verify/+server.ts": {
    access: "public",
  },
  "/src/routes/api/auth/passkey/register/options/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/auth/passkey/register/verify/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/auth/passkey/stepup/options/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/auth/passkey/stepup/verify/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) => (m as never as { POST: (e: never) => unknown }).POST(e),
    },
  },
  "/src/routes/(app)/settings/security/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.startTotp": (m, e) => m.actions.startTotp(e),
      "actions.cancelTotp": (m, e) => m.actions.cancelTotp(e),
      "actions.confirmTotp": (m, e) => m.actions.confirmTotp(e),
      "actions.disableTotp": (m, e) => m.actions.disableTotp(e),
      "actions.regenerateRecoveryCodes": (m, e) =>
        m.actions.regenerateRecoveryCodes(e),
      "actions.renewRecoveryCodes": (m, e) => m.actions.renewRecoveryCodes(e),
      "actions.stepUp": (m, e) => m.actions.stepUp(e),
      "actions.renamePasskey": (m, e) => m.actions.renamePasskey(e),
      "actions.deletePasskey": (m, e) => m.actions.deletePasskey(e),
    },
  },
  "/src/routes/(app)/+layout.server.ts": {
    access: "user",
    handlers: { load: (m, e) => m.load(e) },
  },
  "/src/routes/(app)/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.markChecked": (m, e) => m.actions.markChecked(e),
    },
  },
  "/src/routes/(app)/reports/+page.server.ts": {
    access: "user",
    handlers: { load: (m, e) => m.load(e) },
  },
  "/src/routes/(app)/reports/[kind]/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/reports/year-end/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/payments/export/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/settings/+page.server.ts": {
    access: "user",
    handlers: { load: (m, e) => m.load(e) },
  },
  "/src/routes/(app)/settings/account/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.changePassword": (m, e) => m.actions.changePassword(e),
    },
  },
  "/src/routes/(app)/settings/notifications/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.saveSettings": (m, e) => m.actions.saveSettings(e),
      "actions.saveChannel": (m, e) => m.actions.saveChannel(e),
      "actions.toggleChannel": (m, e) => m.actions.toggleChannel(e),
      "actions.deleteChannel": (m, e) => m.actions.deleteChannel(e),
      "actions.testChannel": (m, e) => m.actions.testChannel(e),
    },
  },
  "/src/routes/(app)/settings/preferences/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.save": (m, e) => m.actions.save(e),
      "actions.setBlur": (m, e) => m.actions.setBlur(e),
    },
  },
  "/src/routes/(app)/settings/changes/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.revert": (m, e) => m.actions.revert(e),
      "actions.revertSelected": (m, e) => m.actions.revertSelected(e),
      "actions.revertAll": (m, e) => m.actions.revertAll(e),
    },
  },
  "/src/routes/(app)/settings/api-tokens/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.create": (m, e) => m.actions.create(e),
      "actions.revoke": (m, e) => m.actions.revoke(e),
      "actions.updateHidden": (m, e) => m.actions.updateHidden(e),
      "actions.updateConnectionHidden": (m, e) =>
        m.actions.updateConnectionHidden(e),
      "actions.revokeConnection": (m, e) => m.actions.revokeConnection(e),
      "actions.renameConnection": (m, e) => m.actions.renameConnection(e),
    },
  },
  "/src/routes/(app)/settings/calendar/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.create": (m, e) => m.actions.create(e),
      "actions.update": (m, e) => m.actions.update(e),
      "actions.remove": (m, e) => m.actions.remove(e),
    },
  },
  "/src/routes/(app)/settings/paperless/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.save": (m, e) => m.actions.save(e),
      "actions.test": (m, e) => m.actions.test(e),
      "actions.setSource": (m, e) => m.actions.setSource(e),
      "actions.setMapping": (m, e) => m.actions.setMapping(e),
      "actions.rotateSecret": (m, e) => m.actions.rotateSecret(e),
      "actions.syncNow": (m, e) => m.actions.syncNow(e),
      "actions.disconnect": (m, e) => m.actions.disconnect(e),
      "actions.toggle": (m, e) => m.actions.toggle(e),
      "actions.uploadReport": (m, e) => m.actions.uploadReport(e),
    },
  },
  "/src/routes/(app)/accounts/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.createInstitution": (m, e) => m.actions.createInstitution(e),
      "actions.updateInstitution": (m, e) => m.actions.updateInstitution(e),
      "actions.deleteInstitution": (m, e) => m.actions.deleteInstitution(e),
      "actions.createAccount": (m, e) => m.actions.createAccount(e),
    },
  },
  "/src/routes/(app)/accounts/[id]/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.updateAccount": (m, e) => m.actions.updateAccount(e),
      "actions.archive": (m, e) => m.actions.archive(e),
      "actions.unarchive": (m, e) => m.actions.unarchive(e),
      "actions.markChecked": (m, e) => m.actions.markChecked(e),
      "actions.deleteAccount": (m, e) => m.actions.deleteAccount(e),
      "actions.addTransaction": (m, e) => m.actions.addTransaction(e),
      "actions.updateTransaction": (m, e) => m.actions.updateTransaction(e),
      "actions.deleteTransaction": (m, e) => m.actions.deleteTransaction(e),
      "actions.addReceipt": (m, e) => m.actions.addReceipt(e),
      "actions.removeReceipt": (m, e) => m.actions.removeReceipt(e),
      "actions.setTaxYear": (m, e) => m.actions.setTaxYear(e),
      "actions.setDeductionYear": (m, e) => m.actions.setDeductionYear(e),
      "actions.setSplits": (m, e) => m.actions.setSplits(e),
      "actions.addSnapshot": (m, e) => m.actions.addSnapshot(e),
      "actions.deleteSnapshot": (m, e) => m.actions.deleteSnapshot(e),
      "actions.addTrade": (m, e) => m.actions.addTrade(e),
      "actions.updateTrade": (m, e) => m.actions.updateTrade(e),
      "actions.deleteTrade": (m, e) => m.actions.deleteTrade(e),
      "actions.setCategory": (m, e) => m.actions.setCategory(e),
      "actions.alwaysCategorize": (m, e) => m.actions.alwaysCategorize(e),
      "actions.unlinkTransfer": (m, e) => m.actions.unlinkTransfer(e),
      "actions.linkTransfer": (m, e) => m.actions.linkTransfer(e),
      "actions.transferCandidates": (m, e) => m.actions.transferCandidates(e),
      "actions.resolveNeedsAmount": (m, e) => m.actions.resolveNeedsAmount(e),
      "actions.linkNeedsAmount": (m, e) => m.actions.linkNeedsAmount(e),
      "actions.enableFillFromTransfers": (m, e) =>
        m.actions.enableFillFromTransfers(e),
      "actions.addPortfolio": (m, e) => m.actions.addPortfolio(e),
      "actions.updatePortfolio": (m, e) => m.actions.updatePortfolio(e),
      "actions.closePortfolio": (m, e) => m.actions.closePortfolio(e),
      "actions.reopenPortfolio": (m, e) => m.actions.reopenPortfolio(e),
      "actions.deletePortfolio": (m, e) => m.actions.deletePortfolio(e),
      "actions.setPortfolioValues": (m, e) => m.actions.setPortfolioValues(e),
      "actions.deletePortfolioValue": (m, e) =>
        m.actions.deletePortfolioValue(e),
    },
  },
  "/src/routes/(app)/pillar-3a/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.setYear": (m, e) => m.actions.setYear(e),
      "actions.addContribution": (m, e) => m.actions.addContribution(e),
      "actions.updateContribution": (m, e) => m.actions.updateContribution(e),
      "actions.deleteContribution": (m, e) => m.actions.deleteContribution(e),
    },
  },
  "/src/routes/api/pillar-3a/buy-in-check/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/api/search-index/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/investments/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.createSecurity": (m, e) => m.actions.createSecurity(e),
      "actions.updateSecurity": (m, e) => m.actions.updateSecurity(e),
      "actions.deleteSecurity": (m, e) => m.actions.deleteSecurity(e),
      "actions.lookup": (m, e) => m.actions.lookup(e),
      "actions.setPrice": (m, e) => m.actions.setPrice(e),
      "actions.deletePrice": (m, e) => m.actions.deletePrice(e),
    },
  },
  "/src/routes/(app)/settings/market-data/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.save": (m, e) => m.actions.save(e),
      "actions.refresh": (m, e) => m.actions.refresh(e),
    },
  },
  "/src/routes/(app)/settings/categories/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.createCategory": (m, e) => m.actions.createCategory(e),
      "actions.updateCategory": (m, e) => m.actions.updateCategory(e),
      "actions.deleteCategory": (m, e) => m.actions.deleteCategory(e),
      "actions.createRule": (m, e) => m.actions.createRule(e),
      "actions.updateRule": (m, e) => m.actions.updateRule(e),
      "actions.deleteRule": (m, e) => m.actions.deleteRule(e),
      "actions.applyRules": (m, e) => m.actions.applyRules(e),
      "actions.addCommonCategories": (m, e) => m.actions.addCommonCategories(e),
    },
  },
  "/src/routes/(app)/budgets/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.createBudget": (m, e) => m.actions.createBudget(e),
      "actions.updateBudget": (m, e) => m.actions.updateBudget(e),
      "actions.deleteBudget": (m, e) => m.actions.deleteBudget(e),
    },
  },
  "/src/routes/(app)/goals/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.create": (m, e) => m.actions.create(e),
      "actions.update": (m, e) => m.actions.update(e),
      "actions.delete": (m, e) => m.actions.delete(e),
    },
  },
  "/src/routes/(app)/forecast/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.createPlanned": (m, e) => m.actions.createPlanned(e),
      "actions.updatePlanned": (m, e) => m.actions.updatePlanned(e),
      "actions.deletePlanned": (m, e) => m.actions.deletePlanned(e),
      "actions.saveSettings": (m, e) => m.actions.saveSettings(e),
    },
  },
  "/src/routes/(app)/pension/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.saveCertificate": (m, e) => m.actions.saveCertificate(e),
      "actions.deleteCertificate": (m, e) => m.actions.deleteCertificate(e),
      "actions.saveProfile": (m, e) => m.actions.saveProfile(e),
    },
  },
  "/src/routes/(app)/payments/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.categorize": (m, e) => m.actions.categorize(e),
    },
  },
  "/src/routes/(app)/search/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
    },
  },
  "/src/routes/(app)/recurring/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.confirm": (m, e) => m.actions.confirm(e),
      "actions.dismiss": (m, e) => m.actions.dismiss(e),
      "actions.restore": (m, e) => m.actions.restore(e),
      "actions.edit": (m, e) => m.actions.edit(e),
    },
  },
  "/src/routes/(app)/review/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
    },
  },
  "/src/routes/(app)/bills/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.confirmSuggestion": (m, e) => m.actions.confirmSuggestion(e),
      "actions.dismissSuggestion": (m, e) => m.actions.dismissSuggestion(e),
      "actions.matchNow": (m, e) => m.actions.matchNow(e),
    },
  },
  "/src/routes/(app)/bills/new/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.upload": (m, e) => m.actions.upload(e),
      "actions.create": (m, e) => m.actions.create(e),
    },
  },
  "/src/routes/(app)/bills/pay/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.fillAddresses": (m, e) => m.actions.fillAddresses(e),
      "actions.saveAddress": (m, e) => m.actions.saveAddress(e),
      "actions.discardFile": (m, e) => m.actions.discardFile(e),
    },
  },
  "/src/routes/(app)/bills/pay/file/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) =>
        (m as unknown as { POST: (event: never) => unknown }).POST(e),
    },
  },
  "/src/routes/(app)/bills/[id]/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.update": (m, e) => m.actions.update(e),
      "actions.cancel": (m, e) => m.actions.cancel(e),
      "actions.uncancel": (m, e) => m.actions.uncancel(e),
      "actions.delete": (m, e) => m.actions.delete(e),
      "actions.allocate": (m, e) => m.actions.allocate(e),
      "actions.removeAllocation": (m, e) => m.actions.removeAllocation(e),
      "actions.dismissSuggestion": (m, e) => m.actions.dismissSuggestion(e),
      "actions.undismiss": (m, e) => m.actions.undismiss(e),
      "actions.attachDocument": (m, e) => m.actions.attachDocument(e),
      "actions.reextract": (m, e) => m.actions.reextract(e),
    },
  },
  "/src/routes/(app)/bills/[id]/document/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/bills/[id]/payment-code/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/payments/[id]/receipts/[receiptId]/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/institutions/[id]/logo/+server.ts": {
    access: "user",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/taxes/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.create": (m, e) => m.actions.create(e),
    },
  },
  "/src/routes/(app)/taxes/[year]/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.saveDetails": (m, e) => m.actions.saveDetails(e),
      "actions.deleteYear": (m, e) => m.actions.deleteYear(e),
      "actions.addCredit": (m, e) => m.actions.addCredit(e),
      "actions.updateCredit": (m, e) => m.actions.updateCredit(e),
      "actions.deleteCredit": (m, e) => m.actions.deleteCredit(e),
      "actions.tag": (m, e) => m.actions.tag(e),
      "actions.untag": (m, e) => m.actions.untag(e),
      "actions.setDeduction": (m, e) => m.actions.setDeduction(e),
      "actions.excludeDeduction": (m, e) => m.actions.excludeDeduction(e),
      "actions.includeDeduction": (m, e) => m.actions.includeDeduction(e),
      "actions.undoDeductionMoves": (m, e) => m.actions.undoDeductionMoves(e),
      "actions.dismissDeductionMoves": (m, e) =>
        m.actions.dismissDeductionMoves(e),
    },
  },
  "/src/routes/(app)/import/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.reviewInbox": (m, e) => m.actions.reviewInbox(e),
      "actions.upload": (m, e) => m.actions.upload(e),
    },
  },
  "/src/routes/(app)/import/[pendingId]/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.confirm": (m, e) => m.actions.confirm(e),
      "actions.changeAccount": (m, e) => m.actions.changeAccount(e),
      "actions.cancel": (m, e) => m.actions.cancel(e),
    },
  },
  "/src/routes/(app)/import/[pendingId]/mapping/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.save": (m, e) => m.actions.save(e),
    },
  },
  "/src/routes/(app)/accounts/[id]/imports/+page.server.ts": {
    access: "user",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.undo": (m, e) => m.actions.undo(e),
    },
  },
  "/src/routes/api/imports/[pendingId]/preview/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) =>
        (m as unknown as { POST: (event: never) => unknown }).POST(e),
    },
  },
  "/src/routes/api/bills/read-code/+server.ts": {
    access: "user",
    handlers: {
      POST: (m, e) =>
        (m as unknown as { POST: (event: never) => unknown }).POST(e),
    },
  },
  "/src/routes/(app)/admin/backup/+page.server.ts": {
    access: "admin",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.download": (m, e) => m.actions.download(e),
    },
  },
  "/src/routes/(app)/admin/backup/download/+server.ts": {
    access: "admin",
    handlers: {
      GET: (m, e) => (m as never as { GET: (e: never) => unknown }).GET(e),
    },
  },
  "/src/routes/(app)/admin/users/+page.server.ts": {
    access: "admin",
    handlers: {
      load: (m, e) => m.load(e),
      "actions.create": (m, e) => m.actions.create(e),
      "actions.delete": (m, e) => m.actions.delete(e),
      "actions.resetTwoFactor": (m, e) => m.actions.resetTwoFactor(e),
      "actions.resetPassword": (m, e) => m.actions.resetPassword(e),
    },
  },
};

const loaders: Record<string, () => Promise<Module>> = {
  ...import.meta.glob("/src/routes/**/+page.server.ts"),
  ...import.meta.glob("/src/routes/**/+layout.server.ts"),
  ...import.meta.glob("/src/routes/**/+server.ts"),
  // A glob skips dot directories unless the pattern names them.
  ...import.meta.glob("/src/routes/.well-known/**/+server.ts"),
} as Record<string, () => Promise<Module>>;

describe("route inventory", () => {
  it("every server route file is listed in the authorization matrix", () => {
    const unlisted = Object.keys(loaders).filter((f) => !(f in matrix));
    expect(unlisted, "add these routes to the matrix in authz.test.ts").toEqual(
      [],
    );
  });

  it("the matrix lists no files that no longer exist", () => {
    const stale = Object.keys(matrix).filter((f) => !(f in loaders));
    expect(stale).toEqual([]);
  });

  it("protected routes declare handlers", () => {
    for (const [file, entry] of Object.entries(matrix)) {
      if (entry.access !== "public") {
        expect(Object.keys(entry.handlers ?? {}), file).not.toHaveLength(0);
      }
    }
  });

  // SvelteKit answers every submission to such a page with a 500; tests that
  // call an action directly do not notice.
  it("no page has a default action next to named ones", async () => {
    const mixed: string[] = [];
    for (const [file, load] of Object.entries(loaders)) {
      const { actions } = await load();
      if (actions?.default && Object.keys(actions).length > 1) mixed.push(file);
    }
    expect(mixed).toEqual([]);
  });
});

describe("app API bridge", () => {
  const files = (routes: readonly { routeId: string }[], file: string) =>
    routes.map((r) => ({
      id: r.routeId,
      file: `/src/routes${r.routeId}/${file}`,
    }));

  const bridged = [
    ...files(pages, "+page.server.ts"),
    ...files(endpoints, "+server.ts"),
  ];

  it.each(bridged)("$file is a user route in the matrix", async ({ file }) => {
    expect(file in matrix, file).toBe(true);
    expect(matrix[file].access, file).toBe("user");
    expect(file in loaders, file).toBe(true);
  });

  it.each(files(pages, "+page.server.ts"))(
    "$file lists every load and action the bridge can run",
    async ({ file }) => {
      const mod = await loaders[file]();
      const exported = [
        ...(typeof mod.load === "function" ? ["load"] : []),
        ...Object.keys(mod.actions ?? {}).map((a) => `actions.${a}`),
      ];
      expect(Object.keys(matrix[file].handlers ?? {})).toEqual(
        expect.arrayContaining(exported),
      );
    },
  );

  it.each(files(endpoints, "+server.ts"))(
    "$file lists every GET and POST handler the bridge can run",
    async ({ file }) => {
      const mod = (await loaders[file]()) as unknown as Record<string, unknown>;
      const exported = ["GET", "POST"].filter(
        (m) => typeof mod[m] === "function",
      );
      expect(Object.keys(matrix[file].handlers ?? {})).toEqual(
        expect.arrayContaining(exported),
      );
    },
  );
});

const protectedCases = Object.entries(matrix)
  .filter(([, e]) => e.access === "user" || e.access === "admin")
  .flatMap(([file, entry]) =>
    Object.entries(entry.handlers ?? {}).map(
      ([name, call]) => ({ file, name, call, access: entry.access }) as const,
    ),
  );

const tokenCases = Object.entries(matrix)
  .filter(([, e]) => e.access === "token")
  .flatMap(([file, entry]) =>
    Object.entries(entry.handlers ?? {}).map(([name, call]) => ({
      file,
      name,
      call,
      scope: entry.scopes?.[name] ?? entry.scope ?? null,
    })),
  );

describe("token authorization", () => {
  useTestDB();

  it("declares a scope decision for every token route", () => {
    for (const [file, entry] of Object.entries(matrix)) {
      if (entry.access !== "token") continue;
      expect("scope" in entry, file).toBe(true);
    }
  });

  it.each(tokenCases)(
    "$file $name rejects requests without a token with 401",
    async ({ file, call }) => {
      const mod = await loaders[file]();
      const res = (await call(mod, ev({ form: {} }))) as Response;
      expect(res.status).toBe(401);
    },
  );

  it.each(tokenCases)(
    "$file $name is not reachable with a session user alone",
    async ({ file, call }) => {
      const user = await createTestUser({ role: "admin" });
      const mod = await loaders[file]();
      const res = (await call(mod, ev({ user, form: {} }))) as Response;
      expect(res.status).toBe(401);
    },
  );

  it.each(tokenCases.filter((c) => c.scope !== null))(
    "$file $name rejects a token without $scope with 403",
    async ({ file, call, scope }) => {
      const user = await createTestUser();
      const mod = await loaders[file]();
      const apiToken = {
        id: "t",
        userId: user.id,
        name: "test token",
        scopes: API_SCOPES.filter((s) => s !== scope),
        categoryIds: null,
        accountIds: null,
      };
      const res = (await call(mod, ev({ apiToken, form: {} }))) as Response;
      expect(res.status).toBe(403);
    },
  );

  it("every scope a token route asks for is a documented one", () => {
    for (const { file, scope } of tokenCases) {
      if (scope !== null) expect(API_SCOPES, file).toContain(scope);
    }
  });
});

describe("authorization", () => {
  useTestDB();

  it.each(protectedCases)(
    "$file $name rejects anonymous callers with 401",
    async ({ file, call }) => {
      const mod = await loaders[file]();
      const r = await outcome(() => call(mod, ev({ form: {} })));
      expect(r).toEqual({ type: "error", status: 401 });
    },
  );

  const adminCases = protectedCases.filter((c) => c.access === "admin");

  it.each(adminCases)(
    "$file $name rejects members with 403",
    async ({ file, call }) => {
      const member = await createTestUser();
      const mod = await loaders[file]();
      const r = await outcome(() =>
        call(
          mod,
          ev({
            user: member,
            form: { userId: member.id },
          }) as never,
        ),
      );
      expect(r).toEqual({ type: "error", status: 403 });
    },
  );

  it("a member cannot create or delete users", async () => {
    const admin = await createTestUser({ role: "admin" });
    const member = await createTestUser();
    const mod =
      await loaders["/src/routes/(app)/admin/users/+page.server.ts"]();

    const created = await outcome(() =>
      mod.actions.create(
        ev({
          user: member,
          form: {
            adminPassword: member.password,
            username: "sneaky",
            password: "a-long-enough-password",
            role: "admin",
          },
        }),
      ),
    );
    const deleted = await outcome(() =>
      mod.actions.delete(ev({ user: member, form: { userId: admin.id } })),
    );
    expect(created).toEqual({ type: "error", status: 403 });
    expect(deleted).toEqual({ type: "error", status: 403 });
    expect((await listUsers()).map((u) => u.id).sort()).toEqual(
      [admin.id, member.id].sort(),
    );
  });

  it("admins can use the admin routes (sanity check of the matrix setup)", async () => {
    const admin = await createTestUser({ role: "admin" });
    const mod =
      await loaders["/src/routes/(app)/admin/users/+page.server.ts"]();
    const r = await outcome(() => mod.load(ev({ user: admin })));
    expect(r.type).toBe("return");
  });
});
