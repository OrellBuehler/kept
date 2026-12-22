<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import Amount from "$lib/components/Amount.svelte";
  import InfoPopover from "$lib/components/dashboard/InfoPopover.svelte";
  import { minor } from "$lib/money";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { CurrencyReview } from "$lib/server/review";

  let {
    review: c,
    year,
    partial,
    excludedTransfers,
  }: {
    review: CurrencyReview;
    year: number;
    partial: boolean;
    excludedTransfers: number;
  } = $props();

  const prefs = usePreferences();

  const percent = $derived(
    new Intl.NumberFormat(prefs.locale, {
      style: "percent",
      maximumFractionDigits: 0,
    }),
  );

  const title = $derived.by(() => {
    if (c.net < 0) return "Spent more than you earned";
    return partial ? "Saved so far" : `Saved in ${year}`;
  });
</script>

<Card.Root class="surface-hero shadow-raised gap-2">
  <Card.Header>
    <Card.Title class="row-span-2 self-center"><h3>{title}</h3></Card.Title>
    <Card.Action class="self-center">
      <InfoPopover label="How is this calculated?">
        <p>Each currency is shown on its own and never converted.</p>
        <p>Every account is counted in full.</p>
        <p>
          Transfers between your own accounts are left out when the other
          account's IBAN is recognised{excludedTransfers > 0
            ? ` (${excludedTransfers} left out in ${year})`
            : ""}.
        </p>
        <p>Refunds reduce the category they belong to.</p>
      </InfoPopover>
    </Card.Action>
  </Card.Header>
  <Card.Content class="space-y-4">
    <div>
      <p class="text-3xl font-semibold tracking-tight sm:text-4xl">
        <Amount value={c.net} currency={c.currency} />
      </p>
      {#if c.savingsRate !== null && c.savingsRate > 0}
        <p class="text-muted-foreground text-sm">
          {percent.format(c.savingsRate)} of your income
        </p>
      {/if}
    </div>
    <dl
      class="grid grid-cols-2 gap-3 border-t pt-4 sm:flex sm:flex-wrap sm:gap-x-10"
    >
      <div>
        <dt class="text-muted-foreground text-xs">Income</dt>
        <dd class="font-medium">
          <Amount value={c.income} currency={c.currency} />
        </dd>
      </div>
      <div>
        <dt class="text-muted-foreground text-xs">Expenses</dt>
        <dd class="font-medium">
          <Amount
            value={minor(c.expenses === 0 ? 0 : -c.expenses)}
            currency={c.currency}
          />
        </dd>
      </div>
      {#if c.netWorth}
        <div>
          <dt class="text-muted-foreground text-xs">Net worth change</dt>
          <dd class="font-medium">
            <Amount value={c.netWorth.change} currency={c.currency} flow />
          </dd>
        </div>
      {/if}
    </dl>
  </Card.Content>
</Card.Root>
