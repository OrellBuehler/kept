<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import CategoryBadge from "$lib/components/CategoryBadge.svelte";
  import { minor, type Minor, type ShareBasis } from "$lib/money";
  import { monthRange, paymentsQuery } from "$lib/payment-links";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { Dashboard } from "$lib/server/dashboard";

  let {
    dashboard: d,
    basis,
    class: className,
  }: { dashboard: Dashboard; basis: ShareBasis; class?: string } = $props();

  const TOP = 5;

  const prefs = usePreferences();

  let showAll = $state(false);

  const summary = $derived(
    basis === "share" && d.shareMonth ? d.shareMonth : d.month,
  );
  const spending = $derived(
    basis === "total" && d.spendingTotal ? d.spendingTotal : d.spending,
  );
  const previousName = $derived(
    prefs.month(summary.previousMonth, "long", false),
  );
  const hasMore = $derived(
    spending.currencies.some((c) => c.items.length > TOP),
  );

  const period = $derived(monthRange(spending.month));
  const uncategorizedHref = $derived(
    resolve("/(app)/payments") +
      paymentsQuery({
        categoryId: null,
        currency: null,
        direction: "out",
        ...period,
      }),
  );
</script>

{#snippet before(value: Minor, currency: string, lead = "")}
  <dd class="text-muted-foreground basis-full text-end text-xs">
    {lead}{previousName} had
    <Amount {value} {currency} class="text-inherit" />
  </dd>
{/snippet}

<Card.Root class={cn("gap-3", className)}>
  <Card.Header>
    <Card.Title class="row-span-2 self-center">
      <h2 class="flex flex-wrap items-baseline gap-x-2">
        This month
        <span class="text-muted-foreground text-sm font-normal">
          {prefs.month(summary.month, "long", false)}
        </span>
      </h2>
    </Card.Title>
    <Card.Action class="self-center">
      <Button variant="ghost" size="sm" href={resolve("/(app)/budgets")}>
        Budgets
      </Button>
    </Card.Action>
  </Card.Header>
  <Card.Content class="space-y-5">
    {#each summary.totals as row, i (row.currency)}
      {@const prev = summary.previousTotals[i]}
      {@const compare =
        prev && (prev.income !== 0 || prev.expenses !== 0) ? prev : null}
      <dl class="space-y-2 text-sm">
        <div class="flex flex-wrap items-baseline justify-between gap-x-3">
          <dt class="text-muted-foreground">
            Net{summary.totals.length > 1 ? ` ${row.currency}` : ""}
          </dt>
          <dd class="text-2xl font-semibold tracking-tight">
            <Amount value={row.net} currency={row.currency} flow />
          </dd>
          {#if compare}
            {@render before(compare.net, row.currency, "So far. ")}
          {/if}
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-x-3">
          <dt class="text-muted-foreground">Income</dt>
          <dd><Amount value={row.income} currency={row.currency} /></dd>
          {#if compare && compare.income !== row.income}
            {@render before(compare.income, row.currency)}
          {/if}
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-x-3">
          <dt class="text-muted-foreground">Expenses</dt>
          <dd>
            <Amount
              value={minor(row.expenses === 0 ? 0 : -row.expenses)}
              currency={row.currency}
            />
          </dd>
          {#if compare && compare.expenses !== row.expenses}
            {@render before(
              minor(compare.expenses === 0 ? 0 : -compare.expenses),
              row.currency,
            )}
          {/if}
        </div>
      </dl>
    {:else}
      <p class="text-muted-foreground text-sm">
        No payments this month or last month.
      </p>
    {/each}

    {#if spending.currencies.length > 0 || spending.uncategorizedCount > 0}
      <div class="space-y-3 border-t pt-4">
        <h3 class="text-sm font-medium">Spending by category</h3>
        {#each spending.currencies as c (c.currency)}
          <div>
            {#if spending.currencies.length > 1}
              <p class="text-muted-foreground mb-1 text-xs font-medium">
                {c.currency}
              </p>
            {/if}
            <ul class="space-y-2">
              {#each showAll ? c.items : c.items.slice(0, TOP) as item (item.categoryId)}
                <li>
                  <!-- eslint-disable svelte/no-navigation-without-resolve -->
                  <a
                    href={resolve("/(app)/payments") +
                      paymentsQuery({
                        categoryId: item.categoryId,
                        currency: c.currency,
                        ...period,
                      })}
                    class="hover:bg-muted/50 focus-visible:ring-ring/50 -mx-1 block rounded-sm px-1 outline-none focus-visible:ring-[3px]"
                  >
                    <span
                      class="flex items-center justify-between gap-3 text-sm"
                    >
                      <CategoryBadge
                        name={item.name}
                        color={item.color}
                        icon={item.icon}
                      />
                      <Amount value={item.spent} currency={c.currency} />
                    </span>
                    <span
                      class="bg-muted mt-1 block h-1 overflow-hidden rounded-full"
                      aria-hidden="true"
                    >
                      <span
                        class="bg-primary block h-full rounded-full"
                        style:width="{Math.max(
                          2,
                          Math.round((item.spent / c.total) * 100),
                        )}%"
                        style:background-color={item.color}
                      ></span>
                    </span>
                  </a>
                  <!-- eslint-enable svelte/no-navigation-without-resolve -->
                </li>
              {/each}
            </ul>
          </div>
        {:else}
          <p class="text-muted-foreground text-sm">
            No spending has a category yet.
            <a
              href={resolve("/(app)/settings/categories")}
              class="text-foreground underline underline-offset-2"
            >
              Set up categories
            </a>
          </p>
        {/each}
        {#if hasMore}
          <Button
            variant="ghost"
            size="sm"
            class="h-9 w-full"
            aria-expanded={showAll}
            onclick={() => (showAll = !showAll)}
          >
            {showAll ? "Show fewer" : "Show all categories"}
          </Button>
        {/if}
        {#if spending.uncategorizedCount > 0}
          <p class="text-sm">
            <!-- eslint-disable svelte/no-navigation-without-resolve -->
            <a
              href={uncategorizedHref}
              class="text-muted-foreground hover:text-foreground underline underline-offset-2"
            >
              <!-- eslint-enable svelte/no-navigation-without-resolve -->
              {spending.uncategorizedCount}
              {spending.uncategorizedCount === 1 ? "payment" : "payments"} without
              a category
            </a>
          </p>
        {/if}
      </div>
    {/if}
  </Card.Content>
</Card.Root>
