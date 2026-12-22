<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { CurrencyReview } from "$lib/server/review";

  let { review: c }: { review: CurrencyReview } = $props();

  const prefs = usePreferences();

  const max = $derived(
    Math.max(1, ...c.months.flatMap((m) => [m.income, m.expenses])),
  );

  function barHeight(value: number) {
    return Math.max(2, Math.round((value / max) * 100));
  }
</script>

<Card.Root class="gap-4">
  <Card.Header>
    <Card.Title><h3>Month by month</h3></Card.Title>
    <Card.Description>
      <span class="inline-flex items-center gap-1">
        <span class="size-2 rounded-full bg-[var(--color-chart-1)]"></span> Income
      </span>
      <span class="ms-3 inline-flex items-center gap-1">
        <span class="size-2 rounded-full bg-[var(--color-chart-5)]"></span> Expenses
      </span>
    </Card.Description>
  </Card.Header>
  <Card.Content>
    <ol class="grid grid-cols-12 gap-1">
      {#each c.months as m (m.month)}
        <li class="flex min-w-0 flex-col items-center gap-1">
          <div class="flex h-32 w-full items-end justify-center gap-0.5">
            <div
              class="w-full max-w-3 rounded-t bg-[var(--color-chart-1)]"
              style:height="{barHeight(m.income)}%"
            ></div>
            <div
              class="w-full max-w-3 rounded-t bg-[var(--color-chart-5)]"
              style:height="{barHeight(m.expenses)}%"
            ></div>
          </div>
          <span class="text-muted-foreground text-[10px] sm:text-xs">
            {prefs.month(m.month, "short", false)}
          </span>
          <span class="sr-only">
            {m.month}: income {prefs.amount(m.income, c.currency)}, expenses {prefs.amount(
              m.expenses,
              c.currency,
            )}
          </span>
        </li>
      {/each}
    </ol>
  </Card.Content>
</Card.Root>
