<script lang="ts">
  import { goto } from "$app/navigation";
  import PaperclipIcon from "@lucide/svelte/icons/paperclip";
  import StickyNoteIcon from "@lucide/svelte/icons/sticky-note";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import { cn } from "$lib/utils";
  import type { PaymentRow } from "./payment-rows";

  let {
    rows,
    groupByDay = true,
    headingLevel = 2,
    onSelect,
    linkState,
    selection,
  }: {
    rows: PaymentRow[];
    /** Rows come sorted by date; otherwise every row carries its own date. */
    groupByDay?: boolean;
    headingLevel?: 2 | 3;
    onSelect?: (id: string) => void;
    /** Arrives as `page.state` on the page a row links to. */
    linkState?: Record<string, unknown>;
    /** Rows get a checkbox and no longer link: the ids ticked so far. */
    selection?: Set<string>;
  } = $props();

  function follow(event: MouseEvent, href: string) {
    const newTab =
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey;
    if (!linkState || event.defaultPrevented || newTab) return;
    event.preventDefault();
    // eslint-disable-next-line svelte/no-navigation-without-resolve
    void goto(href, { state: linkState, persistState: true });
  }

  const prefs = usePreferences();

  const groups = $derived.by(() => {
    const out: { key: string; date: string | null; rows: PaymentRow[] }[] = [];
    for (const row of rows) {
      const date = groupByDay ? row.date : null;
      const last = out[out.length - 1];
      if (last && last.date === date) last.rows.push(row);
      else out.push({ key: row.id, date, rows: [row] });
    }
    return out;
  });

  const rowClass =
    "grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 px-3 py-2.5 text-start sm:grid-cols-[minmax(0,1fr)_minmax(0,16rem)_8.5rem]";
  const actionClass =
    "hover:bg-muted/50 focus-visible:ring-ring/50 outline-none focus-visible:ring-[3px] focus-visible:ring-inset";
</script>

{#snippet content(row: PaymentRow)}
  <span class="col-start-1 row-start-1 flex min-w-0 items-center gap-3">
    {#if row.icon}
      <span
        class={cn(
          "flex size-8 shrink-0 items-center justify-center rounded-full",
          row.color ? "text-white" : "bg-muted text-muted-foreground",
        )}
        style:background-color={row.color}
        aria-hidden="true"
      >
        <row.icon class="size-4" />
      </span>
    {/if}
    <span class="grid min-w-0 flex-1">
      <span class="flex min-w-0 items-center gap-1.5">
        <span class="truncate text-sm font-medium">{row.title}</span>
        {#if row.note}
          <StickyNoteIcon
            class="text-muted-foreground size-3.5 shrink-0"
            aria-label="Has a note"
          />
        {/if}
        {#if row.receipt}
          <PaperclipIcon
            class="text-muted-foreground size-3.5 shrink-0"
            aria-label="Has a receipt"
          />
        {/if}
      </span>
      {#if row.extra}
        <span class="text-muted-foreground truncate text-xs">{row.extra}</span>
      {/if}
    </span>
  </span>
  <span
    class={cn(
      "text-muted-foreground col-span-2 row-start-2 flex min-w-0 flex-wrap items-center gap-x-1.5 text-xs sm:col-span-1 sm:col-start-2 sm:row-start-1",
      row.icon && "ps-11 sm:ps-0",
    )}
  >
    <span class="truncate">
      {#if !groupByDay}{prefs.date(row.date)} ·{/if}
      {#each row.meta as part, i (i)}
        {i > 0 ? ` · ${part}` : part}{#if row.more?.at === i}
          <span class="ms-1" aria-hidden="true">+{row.more.count}</span>
          <span class="sr-only">and {row.more.count} more</span>
        {/if}
      {/each}
    </span>
    {#if row.warning}
      <span
        class="inline-flex items-center gap-1 text-amber-700 dark:text-amber-400"
      >
        <TriangleAlertIcon class="size-3" aria-hidden="true" />
        {row.warning}
      </span>
    {/if}
  </span>
  <span class="col-start-2 row-start-1 text-end sm:col-start-3">
    <Amount
      value={row.amount}
      currency={row.currency}
      flow
      class="text-sm font-medium"
    />
  </span>
{/snippet}

<div class="bg-card divide-y overflow-hidden rounded-lg border">
  {#each groups as group (group.key)}
    <div>
      {#if group.date}
        <svelte:element
          this={`h${headingLevel}`}
          class="bg-muted/50 text-muted-foreground border-b px-3 py-1.5 text-xs font-medium"
        >
          {prefs.date(group.date)}
        </svelte:element>
      {/if}
      <ul class="divide-y">
        {#each group.rows as row (row.id)}
          <li>
            {#if selection}
              <label class="hover:bg-muted/50 flex cursor-pointer items-center">
                <input
                  type="checkbox"
                  class="accent-primary ms-3 size-4 shrink-0"
                  checked={selection.has(row.id)}
                  onchange={(e) => {
                    if (e.currentTarget.checked) selection.add(row.id);
                    else selection.delete(row.id);
                  }}
                />
                <span class={cn(rowClass, "min-w-0 flex-1")}>
                  {@render content(row)}
                </span>
              </label>
            {:else if row.href}
              <!-- eslint-disable svelte/no-navigation-without-resolve -->
              <a
                href={row.href}
                class={cn(rowClass, actionClass)}
                onclick={(e) => follow(e, row.href!)}
              >
                {@render content(row)}
              </a>
              <!-- eslint-enable svelte/no-navigation-without-resolve -->
            {:else if onSelect}
              <button
                type="button"
                class={cn(rowClass, actionClass, "cursor-pointer")}
                onclick={() => onSelect(row.id)}
              >
                {@render content(row)}
              </button>
            {:else}
              <div class={cn(rowClass, row.muted && "opacity-60")}>
                {@render content(row)}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    </div>
  {/each}
</div>
