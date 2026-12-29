<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { resolve } from "$app/paths";
  import { page } from "$app/state";
  import { SvelteURLSearchParams } from "svelte/reactivity";
  import BotIcon from "@lucide/svelte/icons/bot";
  import CogIcon from "@lucide/svelte/icons/cog";
  import KeyRoundIcon from "@lucide/svelte/icons/key-round";
  import SearchIcon from "@lucide/svelte/icons/search";
  import ShieldIcon from "@lucide/svelte/icons/shield";
  import SmartphoneIcon from "@lucide/svelte/icons/smartphone";
  import UndoIcon from "@lucide/svelte/icons/undo-2";
  import UserIcon from "@lucide/svelte/icons/user";
  import HistoryIcon from "@lucide/svelte/icons/history";
  import ListChecksIcon from "@lucide/svelte/icons/list-checks";
  import ListFilterIcon from "@lucide/svelte/icons/list-filter";
  import {
    ACTOR_FILTER_LABELS,
    ACTOR_KIND_LABELS,
    actionLabel,
    diffRows,
    ENTITY_LABELS,
    entityLabel,
    formatSummary,
    MONEY_FIELDS,
    OP_LABELS,
    revertEffect,
    SECURITY_TYPES,
    whoText,
    type FormatContext,
  } from "$lib/changes";
  import { usePreferences } from "$lib/preferences.svelte";
  import { formatFixed } from "$lib/quantity";
  import { clientName } from "$lib/user-agent";
  import { cn } from "$lib/utils";
  import * as Alert from "$lib/components/ui/alert/index.js";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Empty from "$lib/components/ui/empty/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Checkbox } from "$lib/components/ui/checkbox/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import { Label } from "$lib/components/ui/label/index.js";
  import { NativeSelect } from "$lib/components/ui/native-select";
  import NativeSelectOptGroup from "$lib/components/ui/native-select/native-select-opt-group.svelte";
  import NativeSelectOption from "$lib/components/ui/native-select/native-select-option.svelte";
  import ConfirmActionDialog from "$lib/components/ConfirmActionDialog.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import LocalTime from "$lib/components/app/local-time.svelte";
  import PageHeader from "$lib/components/app/page-header.svelte";
  import type { ActionData } from "./$types";
  import type { AuditEntry, AuditKey, AuditPageData } from "./types";

  let { data, form }: { data: AuditPageData; form: ActionData } = $props();

  const prefs = usePreferences();
  const uid = $props.id();

  const ctx: FormatContext = $derived({
    refs: data.refs,
    amount: (v, c) => prefs.amount(v, c),
    quantity: (v) => formatFixed(v, prefs.locale),
    date: (iso) => prefs.date(iso),
    dateTime: (ms) => prefs.dateTime(ms),
    iban: (iban) => prefs.iban(iban),
  });

  /** The query string and fragment of a link to this page. */
  function query(
    params: Record<string, string | null | undefined>,
    hash?: string,
  ) {
    const qs = new SvelteURLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v) qs.set(k, v);
    const text = qs.toString();
    return (text ? `?${text}` : "") + (hash ? `#${hash}` : "");
  }

  /** A form action that keeps the filters and the page of the current URL. */
  function actionUrl(name: string) {
    const qs = new SvelteURLSearchParams(page.url.search);
    return `?${qs.toString()}${qs.size > 0 ? "&" : ""}/${name}`;
  }

  function href(
    params: Record<string, string | null | undefined>,
    hash?: string,
  ) {
    return resolve("/(app)/settings/changes") + query(params, hash);
  }

  const filterParams = $derived({ ...data.filters });

  const filtered = $derived(Object.values(data.filters).some((v) => v));
  const tokenLabel = $derived(
    data.filters.token
      ? (data.actors.find((a) => a.tokenId === data.filters.token)?.label ??
          "this connection")
      : null,
  );
  const tokenKind = $derived(
    data.actors.find((a) => a.tokenId === data.filters.token)?.kind ?? null,
  );

  /** The filters of the panel; the rest is set by the search field and by links. */
  const filterCount = $derived(
    (["actor", "token", "type", "op", "from", "to"] as const).filter(
      (key) => data.filters[key],
    ).length,
  );
  // Folded until asked for, unless a filter is already applied.
  // svelte-ignore state_referenced_locally
  let filterOpen = $state(filterCount > 0);
  let selecting = $state(false);
  let selected = $state<string[]>([]);
  const revertibleIds = $derived(
    new Set(data.items.filter((e) => e.blocked === null).map((e) => e.id)),
  );
  const chosen = $derived(selected.filter((id) => revertibleIds.has(id)));

  let revertTarget = $state<AuditEntry | null>(null);
  let revertOpen = $state(false);
  let selectedOpen = $state(false);
  let allOpen = $state(false);

  const TYPE_GROUPS = [
    {
      label: "Your data",
      all: "data",
      allLabel: "All your data",
      security: false,
    },
    {
      label: "Security",
      all: "security_events",
      allLabel: "All security events",
      security: true,
    },
  ];

  const summaryOf = (entry: AuditEntry) =>
    entry.summary ? formatSummary(entry.summary, ctx) : "";

  function toggle(id: string, on: boolean) {
    selected = on ? [...selected, id] : selected.filter((v) => v !== id);
  }

  function apply(event: Event) {
    (
      event.currentTarget as HTMLSelectElement | HTMLInputElement
    ).form?.requestSubmit();
  }

  function onSearchInput(e: Event & { currentTarget: HTMLInputElement }) {
    // The clear button of a search field empties it without submitting.
    if (e.currentTarget.value === "" && data.filters.q) apply(e);
  }

  function keyName({ label, prefix, active }: AuditKey) {
    return `${label ?? "Unnamed"}${prefix ? ` (${prefix}…)` : ""}${active ? "" : ", no longer active"}`;
  }

  function originLinks({ actor }: AuditEntry) {
    return [
      { label: "All of this sign-in", params: { session: actor.session } },
      {
        label:
          actor.kind === "mcp" ? "All of this app" : "All of this API token",
        params: { token: actor.tokenId },
      },
      { label: "All from this address", params: { q: actor.address } },
    ].filter(({ params }) => Object.values(params)[0]);
  }

  /** What made an entry and from where, one row each. */
  function originRows({ actor }: AuditEntry) {
    const key = data.actors.find((a) => a.tokenId === actor.tokenId);
    return [
      {
        label: actor.kind === "mcp" ? "Connected app" : "API token",
        value: actor.tokenId && (key ? keyName(key) : actor.label),
      },
      { label: "Sent from", value: actor.client && clientName(actor.client) },
      { label: "IP address", value: actor.address },
    ].filter((row) => row.value);
  }

  const result = $derived(
    form && "reverted" in form
      ? (form as {
          reverted: number;
          warnings: string[];
          capped: boolean;
          stoppedAt: { entryId: string; message: string } | null;
        })
      : null,
  );
  const failure = $derived(
    form && "errors" in form
      ? (form as { errors: Record<string, string[]> }).errors
      : undefined,
  );

  const actorIcons = {
    web: UserIcon,
    mcp: BotIcon,
    api: KeyRoundIcon,
    app: SmartphoneIcon,
    admin: ShieldIcon,
    system: CogIcon,
  } as const;

  function entityRef(entry: AuditEntry) {
    if (entry.entityType === "bill" && data.refs.bills[entry.entityId]) {
      return resolve("/(app)/bills/[id]", { id: entry.entityId });
    }
    return null;
  }

  function plural(n: number, one: string, many: string) {
    return `${n} ${n === 1 ? one : many}`;
  }
</script>

<svelte:head>
  <title>Audit log · Settings · Kept</title>
</svelte:head>

<PageHeader
  title="Audit log"
  description="Every change and sign-in, with who made it and from where. Most changes can be undone."
  class="mb-6"
/>

<div class="grid grid-cols-[minmax(0,1fr)] gap-4">
  {#if data.items.length > 0 || filtered}
    <form
      method="GET"
      action={href({})}
      class="grid gap-4"
      aria-label="Search and filter the audit log"
      data-sveltekit-reset="false"
    >
      <div class="flex flex-wrap gap-2">
        <div class="relative w-full sm:w-auto sm:flex-1">
          <SearchIcon
            class="text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2"
            aria-hidden="true"
          />
          <Input
            name="q"
            type="search"
            aria-label="Search the audit log"
            placeholder="Name, amount, API token or IP address"
            maxlength={100}
            value={data.filters.q ?? ""}
            class="ps-9"
            oninput={onSearchInput}
          />
        </div>
        <Button
          type="button"
          variant="outline"
          aria-expanded={filterOpen}
          aria-controls="{uid}-filters"
          onclick={() => (filterOpen = !filterOpen)}
        >
          <ListFilterIcon />
          Filter
          {#if filterCount > 0}
            <Badge variant="secondary">{filterCount}</Badge>
          {/if}
        </Button>
        {#if revertibleIds.size > 0}
          <Button
            type="button"
            variant="outline"
            aria-pressed={selecting}
            onclick={() => {
              selecting = !selecting;
              selected = [];
            }}
          >
            <ListChecksIcon />
            {selecting ? "Done selecting" : "Select"}
          </Button>
        {/if}
      </div>

      <div
        id="{uid}-filters"
        class={cn(
          "grid-cols-2 gap-3 sm:grid-cols-3 [&_[data-slot=native-select-wrapper]]:w-full",
          filterOpen ? "grid" : "hidden",
        )}
      >
        <div class="grid gap-1.5">
          <Label for="{uid}-actor">Who</Label>
          <NativeSelect
            id="{uid}-actor"
            name="actor"
            class="w-full"
            value={data.filters.actor ?? ""}
            onchange={apply}
          >
            <NativeSelectOption value="">Everyone</NativeSelectOption>
            {#each Object.entries(ACTOR_FILTER_LABELS) as [kind, label] (kind)}
              <NativeSelectOption value={kind}>{label}</NativeSelectOption>
            {/each}
          </NativeSelect>
        </div>
        <div class="grid gap-1.5">
          <Label for="{uid}-token">Token or app</Label>
          <NativeSelect
            id="{uid}-token"
            name="token"
            class="w-full"
            value={data.filters.token ?? ""}
            onchange={apply}
          >
            <NativeSelectOption value="">Any</NativeSelectOption>
            {#each data.actors as key (key.tokenId)}
              <NativeSelectOption value={key.tokenId}>
                {ACTOR_KIND_LABELS[key.kind]}: {keyName(key)}
              </NativeSelectOption>
            {/each}
            {#if data.filters.token && !data.actors.some((a) => a.tokenId === data.filters.token)}
              <NativeSelectOption value={data.filters.token}>
                Unknown connection
              </NativeSelectOption>
            {/if}
          </NativeSelect>
        </div>
        <div class="grid gap-1.5">
          <Label for="{uid}-type">What</Label>
          <NativeSelect
            id="{uid}-type"
            name="type"
            class="w-full"
            value={data.filters.type ?? ""}
            onchange={apply}
          >
            <NativeSelectOption value="">Everything</NativeSelectOption>
            {#each TYPE_GROUPS as group (group.all)}
              <NativeSelectOptGroup label={group.label}>
                <NativeSelectOption value={group.all}>
                  {group.allLabel}
                </NativeSelectOption>
                {#each data.entityTypes.filter((t) => SECURITY_TYPES.has(t) === group.security) as type (type)}
                  <NativeSelectOption value={type}>
                    {ENTITY_LABELS[type]?.many ?? type}
                  </NativeSelectOption>
                {/each}
              </NativeSelectOptGroup>
            {/each}
          </NativeSelect>
        </div>
        <div class="grid gap-1.5">
          <Label for="{uid}-op">Action</Label>
          <NativeSelect
            id="{uid}-op"
            name="op"
            class="w-full"
            value={data.filters.op ?? ""}
            onchange={apply}
          >
            <NativeSelectOption value="">Any</NativeSelectOption>
            {#each Object.entries(OP_LABELS) as [op, label] (op)}
              <NativeSelectOption value={op}>{label}</NativeSelectOption>
            {/each}
          </NativeSelect>
        </div>
        <div class="grid gap-1.5">
          <Label for="{uid}-from">From</Label>
          <Input
            id="{uid}-from"
            name="from"
            type="date"
            value={data.filters.from ?? ""}
            onchange={apply}
          />
        </div>
        <div class="grid gap-1.5">
          <Label for="{uid}-to">To</Label>
          <Input
            id="{uid}-to"
            name="to"
            type="date"
            value={data.filters.to ?? ""}
            onchange={apply}
          />
        </div>
      </div>
      {#each ["entity", "session"] as const as key (key)}
        {#if data.filters[key]}
          <input type="hidden" name={key} value={data.filters[key]} />
        {/if}
      {/each}
      <noscript><Button type="submit">Apply</Button></noscript>
    </form>
    {#if filtered}
      <a
        class="text-primary w-fit text-sm underline underline-offset-4"
        href={resolve("/(app)/settings/changes")}
      >
        Clear filters
      </a>
    {/if}
  {/if}

  {#if data.filters.entity}
    <p class="flex flex-wrap items-center gap-2 text-sm">
      <HistoryIcon class="text-muted-foreground size-4" />
      Showing the history of one
      {data.filters.type
        ? entityLabel(data.filters.type).toLowerCase()
        : "record"}.
      <a
        class="text-primary underline underline-offset-4"
        href="{resolve('/(app)/settings/changes')}{query({
          ...filterParams,
          entity: null,
        })}"
      >
        Show all
      </a>
    </p>
  {/if}

  {#if data.filters.session}
    <p class="flex flex-wrap items-center gap-2 text-sm">
      <HistoryIcon class="text-muted-foreground size-4" />
      Showing what was done in one sign-in.
      <a
        class="text-primary underline underline-offset-4"
        href="{resolve('/(app)/settings/changes')}{query({
          ...filterParams,
          session: null,
        })}"
      >
        Show all
      </a>
    </p>
  {/if}

  {#if result}
    <Alert.Root role="status">
      <Alert.Title>
        {result.reverted === 0
          ? "Nothing was undone"
          : `Undid ${plural(result.reverted, "change", "changes")}`}
      </Alert.Title>
      <Alert.Description class="grid gap-1">
        {#if result.stoppedAt}
          <p>
            Stopped at
            <a
              class="text-primary underline underline-offset-4"
              href="#entry-{result.stoppedAt.entryId}"
            >
              one change
            </a>
            and did not try the rest: {result.stoppedAt.message}
          </p>
        {/if}
        {#if result.capped}
          <p>
            Only the newest {data.revertAllLimit} changes were tried. Run it again
            for the rest.
          </p>
        {/if}
        {#each result.warnings as warning, i (i)}
          <p>{warning}</p>
        {/each}
      </Alert.Description>
    </Alert.Root>
  {/if}
  <FormAlert message={failure?.form?.[0]} />

  {#if data.filters.token}
    <Card.Root class="border-primary/40">
      <Card.Content class="flex flex-wrap items-center gap-3">
        <p class="flex min-w-0 flex-1 items-center gap-2 text-sm font-medium">
          {#if tokenKind === "mcp"}<BotIcon
              class="size-4 shrink-0"
            />{:else}<KeyRoundIcon class="size-4 shrink-0" />{/if}
          <span class="break-words">Changes by {tokenLabel}</span>
        </p>
        <Button
          type="button"
          variant="outline"
          class="text-destructive"
          onclick={() => (allOpen = true)}
        >
          <UndoIcon /> Undo all
        </Button>
      </Card.Content>
    </Card.Root>
  {/if}

  {#if chosen.length > 0}
    <div
      class="bg-card sticky top-14 z-10 flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3 shadow-sm"
      role="region"
      aria-label="Selected changes"
    >
      <p class="text-sm">
        {plural(chosen.length, "change", "changes")} selected
      </p>
      <div class="flex gap-2">
        <Button type="button" variant="ghost" onclick={() => (selected = [])}>
          Clear
        </Button>
        <Button
          type="button"
          variant="outline"
          class="text-destructive"
          onclick={() => (selectedOpen = true)}
        >
          <UndoIcon /> Undo selected
        </Button>
      </div>
    </div>
  {/if}

  {#if data.items.length === 0}
    <Empty.Root class="rounded-lg border border-dashed">
      <Empty.Header>
        <Empty.Media variant="icon"><HistoryIcon /></Empty.Media>
        <Empty.Title>
          {filtered ? "Nothing matches" : "Nothing recorded yet"}
        </Empty.Title>
        <Empty.Description>
          {filtered
            ? "Try another word or filter."
            : "Changes and sign-ins by you, an assistant, another app or the mobile app will show up here."}
        </Empty.Description>
      </Empty.Header>
      {#if filtered}
        <Empty.Content>
          <Button variant="outline" href={href({})}>Clear filters</Button>
        </Empty.Content>
      {/if}
    </Empty.Root>
  {:else}
    <Card.Root class="py-0">
      <ol class="divide-y" aria-label="Entries, newest first">
        {#each data.items as entry (entry.id)}
          {@const Icon = actorIcons[entry.actor.kind]}
          {@const rows = diffRows(entry, ctx)}
          {@const link = entityRef(entry)}
          {@const origin = originRows(entry)}
          <li
            id="entry-{entry.id}"
            class="target:bg-accent/60 flex scroll-mt-16 items-start gap-3 px-4 text-sm"
          >
            {#if selecting}
              <div class="flex w-4 shrink-0 justify-center pt-4">
                {#if entry.blocked === null}
                  <Checkbox
                    aria-label="Select: {actionLabel(entry.action)} {summaryOf(
                      entry,
                    )}"
                    checked={chosen.includes(entry.id)}
                    onCheckedChange={(on) => toggle(entry.id, on === true)}
                  />
                {/if}
              </div>
            {/if}
            <details
              class="min-w-0 flex-1"
              open={page.url.hash === `#entry-${entry.id}`}
            >
              <summary
                class="focus-visible:ring-ring/50 flex min-h-13 cursor-pointer list-none items-center gap-3 rounded-md py-2 outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
              >
                <FoldChevron />
                <Icon
                  class={cn(
                    "size-4 shrink-0",
                    entry.actor.kind === "mcp"
                      ? "text-primary"
                      : "text-muted-foreground",
                  )}
                  aria-hidden="true"
                />
                <span class="min-w-0 flex-1">
                  <span class="block break-words">
                    <span class="font-medium">{actionLabel(entry.action)}</span>
                    {#if entry.summary}
                      <span class="text-muted-foreground">
                        · {summaryOf(entry)}
                      </span>
                    {/if}
                  </span>
                  <span class="text-muted-foreground block text-xs">
                    {whoText(entry)}
                    {#if entry.actor.client && !entry.actor.tokenId}
                      · {clientName(entry.actor.client)}
                    {/if}
                    · <LocalTime ms={entry.at} />
                    {#if entry.revertOfEntryId}· made by undo{/if}
                  </span>
                </span>
                {#if entry.revertedAt !== null}
                  <span class="text-muted-foreground text-xs">Undone</span>
                {/if}
              </summary>

              <div class="grid gap-3 ps-7 pb-4">
                {#if rows.length > 0}
                  <dl class="grid gap-2">
                    {#each rows as row (row.field)}
                      <div
                        class={cn(
                          "grid gap-x-3 gap-y-0.5 border-t pt-2",
                          row.before !== null && row.after !== null
                            ? "sm:grid-cols-[8rem_minmax(0,1fr)_minmax(0,1fr)]"
                            : "sm:grid-cols-[8rem_minmax(0,1fr)]",
                        )}
                      >
                        <dt class="text-muted-foreground">{row.label}</dt>
                        {#if row.before !== null}
                          <dd
                            class={cn(
                              "min-w-0 break-words tabular-nums",
                              row.after !== null &&
                                "text-muted-foreground line-through",
                              MONEY_FIELDS.has(row.field) &&
                                row.after !== null &&
                                "sm:text-right",
                            )}
                          >
                            {#if row.after !== null}<span class="sr-only">
                                Before:
                              </span>{/if}{row.before}
                          </dd>
                        {/if}
                        {#if row.after !== null}
                          <dd
                            class={cn(
                              "min-w-0 break-words tabular-nums",
                              MONEY_FIELDS.has(row.field) &&
                                row.before !== null &&
                                "sm:text-right",
                            )}
                          >
                            {#if row.before !== null}<span class="sr-only">
                                After:
                              </span>{/if}{row.after}
                          </dd>
                        {/if}
                      </div>
                    {/each}
                  </dl>
                {/if}

                {#if origin.length > 0}
                  <dl class="bg-muted/50 grid gap-1 rounded-md p-3">
                    {#each origin as row (row.label)}
                      <div
                        class="grid gap-x-3 sm:grid-cols-[8rem_minmax(0,1fr)]"
                      >
                        <dt class="text-muted-foreground">{row.label}</dt>
                        <dd class="min-w-0 break-words">{row.value}</dd>
                      </div>
                    {/each}
                    <p class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs">
                      {#each originLinks(entry) as { label, params } (label)}
                        <a
                          class="underline underline-offset-4"
                          href="{resolve('/(app)/settings/changes')}{query(
                            params,
                          )}"
                        >
                          {label}
                        </a>
                      {/each}
                    </p>
                  </dl>
                {/if}

                <p class="text-muted-foreground text-xs">
                  {entityLabel(entry.entityType)}
                  {#if entry.revertedAt !== null}
                    · Undone <LocalTime ms={entry.revertedAt} />
                  {/if}
                  {#if link}
                    ·
                    <a class="underline underline-offset-4" href={link}>
                      Open bill
                    </a>
                  {/if}
                  ·
                  <a
                    class="underline underline-offset-4"
                    href="{resolve('/(app)/settings/changes')}{query({
                      type: entry.entityType,
                      entity: entry.entityId,
                    })}"
                  >
                    History
                  </a>
                  {#if entry.revertOfEntryId}
                    ·
                    <a
                      class="underline underline-offset-4"
                      href="{resolve('/(app)/settings/changes')}{query(
                        { type: entry.entityType, entity: entry.entityId },
                        `entry-${entry.revertOfEntryId}`,
                      )}"
                    >
                      What it undid
                    </a>
                  {/if}
                  {#if entry.revertedByEntryId}
                    ·
                    <a
                      class="underline underline-offset-4"
                      href="{resolve('/(app)/settings/changes')}{query(
                        { type: entry.entityType, entity: entry.entityId },
                        `entry-${entry.revertedByEntryId}`,
                      )}"
                    >
                      See the undo
                    </a>
                  {/if}
                </p>

                {#if entry.blocked === null}
                  <div>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      class="text-destructive"
                      onclick={() => {
                        revertTarget = entry;
                        revertOpen = true;
                      }}
                    >
                      <UndoIcon /> Undo this change
                    </Button>
                  </div>
                {:else if entry.revertedAt === null && !SECURITY_TYPES.has(entry.entityType)}
                  <p class="text-muted-foreground text-xs">{entry.blocked}</p>
                {/if}
              </div>
            </details>
          </li>
        {/each}
      </ol>
    </Card.Root>

    <nav
      class="flex flex-wrap items-center justify-between gap-2"
      aria-label="Pages"
    >
      {#if !data.isFirstPage}
        <Button variant="outline" href={href(filterParams)}>
          Back to the newest
        </Button>
      {:else}
        <span></span>
      {/if}
      {#if data.nextCursor}
        <Button
          variant="outline"
          href={href({ ...filterParams, before: data.nextCursor })}
        >
          Older entries
        </Button>
      {/if}
    </nav>
  {/if}
</div>

<ConfirmActionDialog
  bind:open={revertOpen}
  title="Undo this change?"
  description={revertTarget
    ? `${actionLabel(revertTarget.action)}${revertTarget.summary ? `: ${summaryOf(revertTarget)}` : ""}. ${revertEffect(revertTarget.action, entityLabel(revertTarget.entityType))} Kept refuses if the data was changed since in a way this would lose.`
    : ""}
  action={actionUrl("revert")}
  fields={{ entryId: revertTarget?.id ?? "" }}
  confirmLabel="Undo change"
  successMessage="Change undone"
/>

<ConfirmActionDialog
  bind:open={selectedOpen}
  title="Undo {plural(chosen.length, 'change', 'changes')}?"
  description="Each change is undone on its own, newest first: what was created is deleted, what was deleted is restored, edited fields go back to their earlier values. Kept stops at the first one it cannot undo and tells you why."
  action={actionUrl("revertSelected")}
  confirmLabel="Undo selected"
  successMessage="Changes undone"
>
  {#each chosen as id (id)}
    <input type="hidden" name="entryId" value={id} />
  {/each}
</ConfirmActionDialog>

<ConfirmActionDialog
  bind:open={allOpen}
  title="Undo all changes of this connection?"
  description="Every change {tokenLabel ??
    'it'} made that can still be undone is undone, newest first, up to {data.revertAllLimit} at a time. Created records are deleted, deleted ones restored, edited fields set back. Kept stops at the first change it cannot undo and tells you why."
  action={actionUrl("revertAll")}
  fields={{ tokenId: data.filters.token ?? "" }}
  confirmLabel="Undo all"
  successMessage="Changes undone"
/>
