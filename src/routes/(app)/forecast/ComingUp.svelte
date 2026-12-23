<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import type { PageData } from "./$types";

  type Planned = PageData["planned"][number];
  type Item = PageData["forecast"]["items"][number];

  interface Row {
    key: string;
    date: string;
    label: string;
    accountId: string | null;
    amount: Item["amount"];
    currency: string;
    billId: string | null;
    seriesId: string | null;
    planned: Planned | null;
  }

  const PREVIEW = 8;

  const prefs = usePreferences();

  let {
    items,
    planned,
    accountNames,
    days,
    to,
    onEdit,
    onDelete,
  }: {
    items: Item[];
    planned: Planned[];
    accountNames: Map<string, string>;
    days: number;
    to: string;
    onEdit: (item: Planned) => void;
    onDelete: (item: Planned) => void;
  } = $props();

  let showAll = $state(false);

  const byId = $derived(new Map(planned.map((p) => [p.id, p])));

  const rows = $derived(
    items
      .map((item, i): Row => {
        const own =
          item.source === "planned" && item.ref
            ? (byId.get(item.ref) ?? null)
            : null;
        return {
          // A recurring series has several items with the same ref.
          key: `${item.source}-${item.ref ?? ""}-${i}`,
          date: own?.date ?? item.date,
          label: item.label,
          accountId: item.accountId,
          amount: item.amount,
          currency: item.currency,
          billId: item.source === "bill" ? (item.ref ?? null) : null,
          seriesId: item.source === "recurring" ? (item.ref ?? null) : null,
          planned: own,
        };
      })
      .toSorted((a, b) => a.date.localeCompare(b.date)),
  );
  const plannedRow = (p: Planned): Row => ({
    key: p.id,
    date: p.date,
    label: p.label,
    accountId: p.accountId,
    amount: p.amount,
    currency: p.currency,
    billId: null,
    seriesId: null,
    planned: p,
  });
  const later = $derived.by(() => {
    const shown = new Set(rows.map((r) => r.planned?.id));
    return planned.filter((p) => !p.over && !shown.has(p.id)).map(plannedRow);
  });
  const past = $derived(planned.filter((p) => p.over).map(plannedRow));
  const visible = $derived(showAll ? rows : rows.slice(0, PREVIEW));
</script>

{#snippet line(row: Row)}
  <li class="flex items-center gap-2 py-2 text-sm">
    <div class="min-w-0 flex-1">
      {#if row.billId}
        <a
          href={resolve("/(app)/bills/[id]", { id: row.billId })}
          class="focus-visible:ring-ring/50 block rounded-sm font-medium wrap-anywhere underline-offset-2 outline-none hover:underline focus-visible:ring-[3px]"
        >
          {row.label}
        </a>
      {:else if row.seriesId}
        <a
          href="{resolve('/(app)/recurring')}#series-{row.seriesId}"
          class="focus-visible:ring-ring/50 block rounded-sm font-medium wrap-anywhere underline-offset-2 outline-none hover:underline focus-visible:ring-[3px]"
        >
          {row.label}
        </a>
      {:else}
        <p class="font-medium wrap-anywhere">{row.label}</p>
      {/if}
      <p class="text-muted-foreground text-xs wrap-anywhere">
        {prefs.date(row.date)} ·
        {row.accountId
          ? (accountNames.get(row.accountId) ?? "Account")
          : "No account"}
        · {row.billId
          ? "Bill"
          : row.seriesId
            ? "Recurring"
            : row.planned?.over
              ? "Past, not counted"
              : "Planned"}
      </p>
    </div>
    <Amount
      value={row.amount}
      currency={row.currency}
      flow
      class={row.planned?.over ? "text-muted-foreground" : undefined}
    />
    <div class="size-9 shrink-0">
      {#if row.planned}
        {@const item = row.planned}
        <DropdownMenu.Root>
          <DropdownMenu.Trigger>
            {#snippet child({ props })}
              <Button
                {...props}
                variant="ghost"
                size="icon"
                aria-label="Actions for {item.label}"
              >
                <MoreHorizontalIcon />
              </Button>
            {/snippet}
          </DropdownMenu.Trigger>
          <DropdownMenu.Content align="end">
            <DropdownMenu.Item onSelect={() => onEdit(item)}>
              <PencilIcon /> Edit
            </DropdownMenu.Item>
            <DropdownMenu.Item
              variant="destructive"
              onSelect={() => onDelete(item)}
            >
              <Trash2Icon /> Delete
            </DropdownMenu.Item>
          </DropdownMenu.Content>
        </DropdownMenu.Root>
      {/if}
    </div>
  </li>
{/snippet}

{#snippet folded(list: Row[], title: string)}
  <Collapsible.Root>
    <Collapsible.Trigger
      class="text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 w-[calc(100%+1rem)] items-center gap-2 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
    >
      <FoldChevron />
      <span>{title}</span>
    </Collapsible.Trigger>
    <Collapsible.Content>
      <ul class="divide-y">
        {#each list as row (row.key)}{@render line(row)}{/each}
      </ul>
    </Collapsible.Content>
  </Collapsible.Root>
{/snippet}

<Card.Root>
  <Card.Header>
    <Card.Title>Coming up</Card.Title>
    <Card.Description>
      Unpaid bills, planned and recurring payments, next {days} days. Overdue bills
      count today.
    </Card.Description>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-2">
    {#if rows.length === 0}
      <p class="text-muted-foreground text-sm">
        Nothing expected in this period. Add a planned payment, such as a salary
        or a tax instalment, to see its effect.
      </p>
    {:else}
      <ul class="divide-y">
        {#each visible as row (row.key)}{@render line(row)}{/each}
      </ul>
      {#if rows.length > PREVIEW}
        <Button
          variant="ghost"
          size="sm"
          class="w-fit"
          aria-expanded={showAll}
          onclick={() => (showAll = !showAll)}
        >
          {showAll ? "Show fewer" : `Show all ${rows.length}`}
        </Button>
      {/if}
    {/if}

    {#if later.length > 0}
      {@render folded(
        later,
        `${later.length} planned ${later.length === 1 ? "payment" : "payments"} after ${prefs.date(to)}`,
      )}
    {/if}
    {#if past.length > 0}
      {@render folded(
        past,
        `${past.length} past planned ${past.length === 1 ? "payment" : "payments"}, not counted`,
      )}
    {/if}
  </Card.Content>
</Card.Root>
