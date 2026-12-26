import { fail } from "@sveltejs/kit";
import { requireUser } from "$lib/server/auth/guards";
import {
  calendarLinkSchema,
  createCalendarLink,
  listCalendarLinks,
  MAX_CALENDAR_LINKS,
  removeCalendarLink,
  updateCalendarLink,
} from "$lib/server/calendar/links";
import { publicOrigin } from "$lib/server/external-api/urls";
import { parseForm, safeValues } from "$lib/server/forms";
import { isPrivateLiteralHost } from "$lib/server/net/private-network";
import { ledgerFailure } from "$lib/server/ledger/http";
import { idFormSchema } from "$lib/server/ledger/schemas";
import type { Actions, PageServerLoad } from "./$types";

const isLocalName = (address: string) => {
  const host = new URL(address).hostname;
  return !/[.:]/.test(host) || /\.(local|lan|internal|home\.arpa)$/.test(host);
};

const FIELDS = ["id", "name", "showAmounts"] as const;

export const load: PageServerLoad = async ({ locals }) => {
  const user = requireUser(locals);
  return {
    links: await listCalendarLinks(user.id),
    max: MAX_CALENDAR_LINKS,
  };
};

export const actions: Actions = {
  create: async ({ locals, request, url }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, FIELDS);
    const parsed = parseForm(calendarLinkSchema, form);
    if (!parsed.ok) {
      return fail(400, { action: "create", errors: parsed.errors, values });
    }
    try {
      const { id, token } = await createCalendarLink(user.id, parsed.data);
      const address = `${publicOrigin(url)}/calendar/${token}.ics`;
      return {
        success: true as const,
        action: "create" as const,
        id,
        url: address,
        localOnly: isPrivateLiteralHost(address) || isLocalName(address),
      };
    } catch (err) {
      return ledgerFailure("create", err, values);
    }
  },

  update: async ({ locals, request }) => {
    const user = requireUser(locals);
    const form = await request.formData();
    const values = safeValues(form, FIELDS);
    const parsed = parseForm(
      calendarLinkSchema.extend(idFormSchema("id").shape),
      form,
    );
    if (!parsed.ok) {
      return fail(400, { action: "update", errors: parsed.errors, values });
    }
    const { id, ...input } = parsed.data;
    try {
      await updateCalendarLink(user.id, id, input);
      return { success: true as const, action: "update" as const };
    } catch (err) {
      return ledgerFailure("update", err, values);
    }
  },

  remove: async ({ locals, request }) => {
    const user = requireUser(locals);
    const parsed = parseForm(idFormSchema("id"), await request.formData());
    if (!parsed.ok) {
      return fail(400, { action: "remove", errors: parsed.errors });
    }
    try {
      await removeCalendarLink(user.id, parsed.data.id);
      return { success: true as const, action: "remove" as const };
    } catch (err) {
      return ledgerFailure("remove", err);
    }
  },
};
