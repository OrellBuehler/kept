<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import * as Tabs from "$lib/components/ui/tabs";
  import Amount from "$lib/components/Amount.svelte";
  import { minor, type Minor } from "$lib/money";
  import { changeQuery } from "$lib/payment-links";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { CurrencyReview } from "$lib/server/review";

  let {
    review: c,
    year,
    period,
  }: {
    review: CurrencyReview;
    year: number;
    /** What the review covers, for the links to the payments behind a row. */
    period: { from: string; to: string };
  } = $props();

  const prefs = usePreferences();

  const percent = $derived(
    new Intl.NumberFormat(prefs.locale, {
      style: "percent",
      maximumFractionDigits: 0,
    }),
  );

  type Row = {
    key: string;
    name: string;
    detail: string;
    value: Minor;
    flow?: boolean;
    href?: string;
  };

  const tabs = $derived.by(() => {
    const list: {
      value: string;
      label: string;
      title: string;
      empty: string;
      rows: Row[];
    }[] = [
      {
        value: "payees",
        label: "Paid to",
        title: "Who you paid the most",
        empty: "No payments with a name.",
        rows: c.counterparties.map((p) => ({
          key: p.name,
          name: p.name,
          detail: `${p.count} ${p.count === 1 ? "payment" : "payments"}`,
          value: minor(p.spent),
        })),
      },
      ...[
        {
          value: "expenses",
          label: "Money out",
          title: "Your largest single payments",
          empty: "No money out.",
          list: c.largestExpenses,
        },
        {
          value: "income",
          label: "Money in",
          title: "The most you received at once",
          empty: "No money in.",
          list: c.largestIncome,
        },
      ].map(({ list, ...tab }) => ({
        ...tab,
        rows: list.map((t) => ({
          key: t.id,
          name: t.counterparty ?? "No name",
          detail: [prefs.date(t.bookingDate), t.categoryName]
            .filter(Boolean)
            .join(" · "),
          value: t.amount,
          flow: true,
        })),
      })),
    ];
    if (c.hasPreviousYear && c.changes.length > 0) {
      list.push({
        value: "changes",
        label: `vs ${year - 1}`,
        title: `Biggest differences from ${year - 1}`,
        empty: "No differences.",
        rows: c.changes.map((ch) => {
          const side = ch.side === "income" ? "Income" : "Expenses";
          const direction = ch.change > 0 ? "up" : "down";
          const pct =
            ch.changePct === null
              ? "new"
              : `${direction} ${percent.format(Math.abs(ch.changePct))}`;
          const query = changeQuery(ch, c.currency, period);
          return {
            key: `${ch.side}:${ch.categoryId ?? "none"}`,
            name: ch.name,
            detail: `${side} ${pct}`,
            value: minor(Math.abs(ch.change)),
            href:
              query === null ? undefined : resolve("/(app)/payments") + query,
          };
        }),
      });
    }
    return list;
  });

  let selected = $state("payees");
  const active = $derived(
    tabs.some((t) => t.value === selected) ? selected : "payees",
  );
</script>

{#snippet content(row: Row)}
  <span class="block min-w-0">
    <span class="block text-sm font-medium break-words">{row.name}</span>
    <span class="text-muted-foreground block text-xs">{row.detail}</span>
  </span>
  <Amount
    value={row.value}
    currency={c.currency}
    flow={row.flow}
    class="text-sm"
  />
{/snippet}

<Card.Root class="gap-3">
  <Card.Header>
    <Card.Title><h3>Highlights</h3></Card.Title>
  </Card.Header>
  <Card.Content>
    <Tabs.Root
      bind:value={
        () => active,
        (v) => {
          selected = v;
        }
      }
    >
      <Tabs.List class="h-10 w-full sm:w-fit">
        {#each tabs as tab (tab.value)}
          <Tabs.Trigger
            value={tab.value}
            class="min-w-0 px-1 text-xs sm:px-3 sm:text-sm"
          >
            {tab.label}
          </Tabs.Trigger>
        {/each}
      </Tabs.List>
      {#each tabs as tab (tab.value)}
        <Tabs.Content value={tab.value}>
          <p class="text-muted-foreground mt-2 text-sm">{tab.title}</p>
          {#if tab.rows.length === 0}
            <p class="py-2 text-sm">{tab.empty}</p>
          {:else}
            <ul class="divide-y">
              {#each tab.rows as row (row.key)}
                <li>
                  {#if row.href}
                    <!-- eslint-disable svelte/no-navigation-without-resolve -->
                    <a
                      href={row.href}
                      class="hover:bg-muted/50 focus-visible:ring-ring/50 flex items-center justify-between gap-3 py-2 outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
                    >
                      {@render content(row)}
                    </a>
                    <!-- eslint-enable svelte/no-navigation-without-resolve -->
                  {:else}
                    <div class="flex items-center justify-between gap-3 py-2">
                      {@render content(row)}
                    </div>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
        </Tabs.Content>
      {/each}
    </Tabs.Root>
  </Card.Content>
</Card.Root>
