import type {
  ACTOR_KIND_LABELS,
  ChangeReferencesLike,
  OP_LABELS,
} from "$lib/changes";

type ActorKind = keyof typeof ACTOR_KIND_LABELS;

export interface AuditActor {
  kind: ActorKind;
  tokenId: string | null;
  label: string | null;
  /** The sign-in it was made in; null for keys, the system and older entries. */
  session: string | null;
  address: string | null;
  /** The User-Agent. */
  client: string | null;
}

export interface AuditEntry {
  id: string;
  seq: number;
  at: number;
  actor: AuditActor;
  action: string;
  entityType: string;
  entityId: string;
  summary: string | null;
  before: Record<string, unknown> | null;
  after: Record<string, unknown> | null;
  revertedAt: number | null;
  revertedByEntryId: string | null;
  /** Set on an undo: the entry it undid. */
  revertOfEntryId: string | null;
  /** Why it cannot be undone, or null when it can be tried. */
  blocked: string | null;
}

export interface AuditKey {
  kind: ActorKind;
  tokenId: string;
  label: string | null;
  /** The first characters of an API token. */
  prefix: string | null;
  /** False once it was revoked, expired or removed. */
  active: boolean;
}

export interface AuditPageData {
  filters: Record<
    "actor" | "token" | "type" | "entity" | "session" | "from" | "to" | "q",
    string | null
  > & { op: keyof typeof OP_LABELS | null };
  isFirstPage: boolean;
  items: AuditEntry[];
  nextCursor: string | null;
  refs: ChangeReferencesLike;
  actors: AuditKey[];
  entityTypes: string[];
  revertAllLimit: number;
}
