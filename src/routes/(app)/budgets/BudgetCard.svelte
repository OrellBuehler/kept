<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Button } from "$lib/components/ui/button";
  import { Progress } from "$lib/components/ui/progress";
  import Amount from "$lib/components/Amount.svelte";
  import CategoryBadge from "$lib/components/CategoryBadge.svelte";
  import { minor } from "$lib/money";
  import { resolve } from "$app/paths";
  import { monthRange, paymentsQuery } from "$lib/payment-links";
  import { cn } from "$lib/utils";
  import MoreHorizontalIcon from "@lucide/svelte/icons/ellipsis";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import type { PageData } from "./$types";

  type Report = PageData["report"]["currencies"][number];
  type Row = Report["rows"][number];

  let {
    report,
    month,
    onAdd,
    onEdit,
    onDelete,
  }: {
    report: Report;
    /** "YYYY-MM", for the links to the payments behind a row. */
    month: string;
    onAdd: (currency: string, categoryId?: string) => void;
    onEdit: (row: Row, currency: string) => void;
    onDelete: (row: Row) => void;
  } = $props();

  const hasBudgets = $derived(report.rows.length > 0);
  let unbudgetedChoice = $state<boolean | null>(null);
  const unbudgetedOpen = $derived(unbudgetedChoice ?? !hasBudgets);

  const rows = $derived(
    report.rows.toSorted((a, b) => Number(b.over) - Number(a.over)),
  );
  const overRows = $derived(report.rows.filter((r) => r.over));
  const left = $derived(minor(report.totalBudget - report.totalSpent));
  const unbudgetedTotal = $derived(
    minor(report.unbudgeted.reduce((sum, r) => sum + r.spent, 0)),
  );

  const label = (r: { categoryName: string; parentName: string | null }) =>
    r.parentName ? `${r.parentName} / ${r.categoryName}` : r.categoryName;

  function percent(spent: number, budget: number) {
    return Math.max(0, Math.min(100, Math.round((spent / budget) * 100)));
  }

  const paymentsHref = (categoryId: string, direct = false) =>
    resolve("/(app)/payments") +
    paymentsQuery({
      categoryId,
      currency: report.currency,
      direct,
      ...monthRange(month),
    });
  const linkClass =
    "focus-visible:ring-ring/50 min-w-0 flex-1 rounded-sm underline-offset-4 outline-none hover:underline focus-visible:ring-[3px]";

  const barClass = (over: boolean) =>
    cn("bg-muted", over && "[&_[data-slot=progress-indicator]]:bg-destructive");
</script>

<Card.Root>
  <Card.Header class="grid-cols-1">
    {#if hasBudgets}
      <Card.Description>
        {left < 0 ? "Spent more than your budgets" : "Left in your budgets"}
      </Card.Description>
      <p
        class={cn(
          "flex items-center gap-2 text-3xl font-semibold tracking-tight",
          left < 0 && "text-destructive",
        )}
      >
        {#if left < 0}
          <TriangleAlertIcon class="size-6 shrink-0" aria-hidden="true" />
          <span>
            <Amount value={minor(-left)} currency={report.currency} /> over
          </span>
        {:else}
          <Amount value={left} currency={report.currency} />
        {/if}
      </p>
      <Progress
        value={percent(report.totalSpent, report.totalBudget)}
        max={100}
        aria-label="Spent of all budgets"
        class={barClass(left < 0)}
      />
      <p class="text-muted-foreground text-sm">
        <Amount
          value={report.totalSpent}
          currency={report.currency}
          class="text-muted-foreground"
        /> spent of
        <Amount
          value={report.totalBudget}
          currency={report.currency}
          class="text-muted-foreground"
        />
        budgeted
      </p>
      {#if overRows.length > 0}
        <p
          class="text-destructive flex items-start gap-1.5 text-sm font-medium"
        >
          <TriangleAlertIcon
            class="mt-0.5 size-4 shrink-0"
            aria-hidden="true"
          />
          <span class="min-w-0 wrap-anywhere">
            Over budget: {overRows.map(label).join(", ")}
          </span>
        </p>
      {/if}
    {:else}
      <Card.Title>No {report.currency} budget yet</Card.Title>
      <Card.Description>
        A budget is a monthly spending limit for a category. You then see what
        is left of it.
      </Card.Description>
      <Button class="mt-2 w-fit" onclick={() => onAdd(report.currency)}>
        <PlusIcon /> Add budget
      </Button>
    {/if}
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-3">
    {#if hasBudgets}
      <ul class="divide-y border-t">
        {#each rows as row (row.budgetId)}
          <li class="grid grid-cols-[minmax(0,1fr)] gap-1.5 py-3">
            <div class="flex items-center gap-2">
              <!-- eslint-disable svelte/no-navigation-without-resolve -->
              <a href={paymentsHref(row.categoryId)} class={linkClass}>
                <CategoryBadge
                  name={label(row)}
                  color={row.color}
                  icon={row.icon}
                  class="text-sm font-medium [&>span:last-child]:wrap-anywhere [&>span:last-child]:whitespace-normal"
                />
              </a>
              <!-- eslint-enable svelte/no-navigation-without-resolve -->
              <span
                class={cn(
                  "flex shrink-0 items-center gap-1 text-sm",
                  row.over && "text-destructive font-medium",
                )}
              >
                {#if row.over}
                  <TriangleAlertIcon class="size-4" aria-hidden="true" />
                  <Amount
                    value={minor(-row.remaining)}
                    currency={report.currency}
                  /> over
                {:else}
                  <Amount value={row.remaining} currency={report.currency} /> left
                {/if}
              </span>
              <DropdownMenu.Root>
                <DropdownMenu.Trigger>
                  {#snippet child({ props })}
                    <Button
                      {...props}
                      variant="ghost"
                      size="icon"
                      class="-me-2"
                      aria-label="Actions for {label(row)}"
                    >
                      <MoreHorizontalIcon />
                    </Button>
                  {/snippet}
                </DropdownMenu.Trigger>
                <DropdownMenu.Content align="end">
                  <DropdownMenu.Item
                    onSelect={() => onEdit(row, report.currency)}
                  >
                    <PencilIcon /> Edit
                  </DropdownMenu.Item>
                  <DropdownMenu.Item
                    variant="destructive"
                    onSelect={() => onDelete(row)}
                  >
                    <Trash2Icon /> Delete
                  </DropdownMenu.Item>
                </DropdownMenu.Content>
              </DropdownMenu.Root>
            </div>
            <Progress
              value={percent(row.spent, row.budget)}
              max={100}
              aria-label="{label(row)} spent"
              class={barClass(row.over)}
            />
            <p class="text-muted-foreground text-xs">
              <Amount
                value={row.spent}
                currency={report.currency}
                class="text-muted-foreground"
              /> of
              <Amount
                value={row.budget}
                currency={report.currency}
                class="text-muted-foreground"
              />
            </p>
          </li>
        {/each}
      </ul>
    {/if}

    {#if report.unbudgeted.length > 0}
      <Collapsible.Root
        bind:open={() => unbudgetedOpen, (v) => (unbudgetedChoice = v)}
      >
        <Collapsible.Trigger
          class="text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 w-[calc(100%+1rem)] items-center gap-2 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
        >
          <FoldChevron />
          <span>
            Spent without a budget:
            <Amount
              value={unbudgetedTotal}
              currency={report.currency}
              class="text-muted-foreground"
            />
          </span>
        </Collapsible.Trigger>
        <Collapsible.Content>
          <ul class="divide-y">
            {#each report.unbudgeted as row (row.categoryId)}
              <li class="flex items-center gap-2 py-1">
                <!-- eslint-disable svelte/no-navigation-without-resolve -->
                <!-- Without a budget a parent counts its own payments only. -->
                <a
                  href={paymentsHref(row.categoryId, row.parentName === null)}
                  class={linkClass}
                >
                  <CategoryBadge
                    name={label(row)}
                    color={row.color}
                    icon={row.icon}
                    class="text-sm"
                  />
                </a>
                <!-- eslint-enable svelte/no-navigation-without-resolve -->
                <Amount
                  value={row.spent}
                  currency={report.currency}
                  class="text-sm"
                />
                <Button
                  variant="ghost"
                  size="sm"
                  class="-me-2 max-sm:size-9 max-sm:px-0"
                  aria-label="Set a budget for {label(row)}"
                  onclick={() => onAdd(report.currency, row.categoryId)}
                >
                  <PlusIcon />
                  <span class="max-sm:sr-only">Set budget</span>
                </Button>
              </li>
            {/each}
          </ul>
        </Collapsible.Content>
      </Collapsible.Root>
    {/if}
  </Card.Content>
</Card.Root>
