import { fail, redirect } from "@sveltejs/kit";
import { z } from "zod";
import { requireUser } from "$lib/server/auth/guards";
import {
  buildPreview,
  confirmImport,
  deletePending,
  MAPPING_REQUIRED,
} from "$lib/server/imports";
import { autoMatchQuietly } from "$lib/server/bills/auto-match";
import { ledgerFailure, orNotFoundAsync } from "$lib/server/ledger/http";
import type { Actions, PageServerLoad } from "./$types";

const PAGE_SIZE = 100;

const querySchema = z.object({
  page: z.coerce.number().int().min(1).catch(1),
  filter: z.enum(["all", "new", "replaces_mirror", "duplicate"]).catch("all"),
});

/** Ids of the payments added by hand that are not the matching row of the file. */
const separateSchema = z.array(z.string().min(1).max(64)).max(10_000);

export const load: PageServerLoad = async ({ locals, params, url }) => {
  const user = requireUser(locals);
  const preview = await orNotFoundAsync(() =>
    buildPreview(user.id, params.pendingId),
  );
  const query = querySchema.parse({
    page: url.searchParams.get("page") ?? undefined,
    filter: url.searchParams.get("filter") ?? undefined,
  });
  const filtered = preview.rows.filter(
    (r) =>
      query.filter === "all" ||
      (query.filter === "duplicate"
        ? r.status === "duplicate" || r.status === "duplicate_in_file"
        : r.status === query.filter ||
          // Released apps count these as new, too.
          (query.filter === "new" && r.status === "replaces_manual")),
  );
  const pageCount = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  const page = Math.min(query.page, pageCount);
  return {
    ...preview,
    rows: filtered.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE),
    filter: query.filter,
    page,
    pageSize: PAGE_SIZE,
    pageCount,
    filteredTotal: filtered.length,
    needsMapping: preview.errors.includes(MAPPING_REQUIRED),
    canConfirm: preview.errors.length === 0,
  };
};

export const actions: Actions = {
  confirm: async ({ locals, params, request }) => {
    const user = requireUser(locals);
    const separate = separateSchema.safeParse(
      (await request.formData()).getAll("separate"),
    );
    if (!separate.success) {
      return fail(400, {
        action: "confirm",
        errors: { form: ["Reload the page and choose the payments again."] },
        values: {},
      });
    }
    let target: string;
    try {
      const done = await confirmImport(user.id, params.pendingId, {
        separate: new Set(separate.data),
      });
      const { paired, replaced, mirrored, needsAmount } = done.transfers;
      const linked = paired + replaced;
      const query = new URLSearchParams({ imported: done.importId });
      if (done.replacedManual > 0) {
        query.set("matched", String(done.replacedManual));
      }
      if (linked > 0) query.set("linked", String(linked));
      if (mirrored > 0) query.set("mirrored", String(mirrored));
      if (needsAmount > 0) query.set("needsAmount", String(needsAmount));
      target = `/accounts/${done.accountId}?${query}`;
    } catch (err) {
      return ledgerFailure("confirm", err);
    }
    await autoMatchQuietly(user.id);
    redirect(303, target);
  },

  cancel: async ({ locals, params }) => {
    const user = requireUser(locals);
    try {
      await deletePending(user.id, params.pendingId);
    } catch (err) {
      return ledgerFailure("cancel", err);
    }
    redirect(303, "/import");
  },
};
