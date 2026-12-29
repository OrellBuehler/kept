import type { ACTOR_KIND_LABELS, OP_LABELS } from "$lib/changes";
import type { PageData } from "./$types";

/** What the Go server answers for this page. */
export interface AuditActor {
  kind: keyof typeof ACTOR_KIND_LABELS;
  tokenId: string | null;
  label: string | null;
  /** The sign-in it was made in; null for keys, the system and older entries. */
  session: string | null;
  address: string | null;
  /** The User-Agent. */
  client: string | null;
}

export type AuditEntry = Omit<PageData["items"][number], "actor"> & {
  actor: AuditActor;
};

export interface AuditKey {
  kind: AuditActor["kind"];
  tokenId: string;
  label: string | null;
  /** The first characters of an API token. */
  prefix: string | null;
  /** False once it was revoked, expired or removed. */
  active: boolean;
}

export type AuditPageData = Omit<PageData, "filters" | "items" | "actors"> & {
  filters: Record<
    "actor" | "token" | "type" | "entity" | "session" | "from" | "to" | "q",
    string | null
  > & { op: keyof typeof OP_LABELS | null };
  items: AuditEntry[];
  actors: AuditKey[];
};
