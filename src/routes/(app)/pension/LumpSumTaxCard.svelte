<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import type { Minor } from "$lib/money";
  import { PENSION_CURRENCY } from "$lib/pension";
  import { cn } from "$lib/utils";
  import type { LumpSumTax } from "./types";
  import { taxOf } from "./view";

  let {
    tax,
    canton,
    stale,
    onEditProfile,
  }: {
    tax: LumpSumTax | null;
    canton: string | null;
    /** The server still calculates it for what was just changed. */
    stale: boolean;
    onEditProfile: () => void;
  } = $props();

  const currency = PENSION_CURRENCY;
  const shown = $derived(tax && taxOf(tax));
</script>

{#snippet line(label: string, value: Minor, strong = false)}
  <div
    class={cn(
      "flex flex-wrap justify-between gap-x-4",
      strong && "border-t pt-1 font-medium",
    )}
  >
    <dt class={cn(!strong && "text-muted-foreground")}>{label}</dt>
    <dd class="ms-auto text-end">
      <Amount {value} {currency} whole />
    </dd>
  </div>
{/snippet}

<Card.Root>
  <Card.Header>
    <Card.Title><h2>Tax when it is paid out</h2></Card.Title>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#if tax && shown}
      <div
        class={cn("grid gap-4 transition-opacity", stale && "opacity-50")}
        aria-busy={stale}
      >
        <p aria-live="polite" aria-atomic="true">
          About <Amount value={shown.tax} {currency} whole /> tax, once.
          <Amount value={shown.net} {currency} whole /> is left.
        </p>
        {#each shown.payouts as p (p.year)}
          <div class="grid gap-1 text-sm">
            {#if shown.payouts.length > 1}
              <h3 class="font-medium">{p.year}</h3>
            {/if}
            <dl class="grid gap-1">
              {#if p.pensionFund > 0}
                {@render line("Pension fund", p.pensionFund)}
              {/if}
              {#if p.pillar3a > 0}
                {@render line("Pillar 3a", p.pillar3a)}
              {/if}
              {@render line("Federal tax", p.federalTax)}
              {@render line("Tax of canton and municipality", p.cantonalTax)}
              {@render line("Left", p.net, true)}
            </dl>
          </div>
        {/each}
        {#if shown.savedApart > 0}
          <p class="text-sm">
            What is paid out in the same year is taxed together. With pillar 3a
            in an earlier year than the pension fund it would be about
            <Amount value={shown.savedApart} {currency} whole /> less.
          </p>
        {/if}
        <p class="text-muted-foreground text-xs">
          With the rates of {tax.ratesOf} in {tax.canton.town}
          {tax.married ? "for married couples" : "for single people"}, without
          church tax. Other municipalities differ.
          {#if tax.married}
            In most cantons, what your partner is paid out in the same year
            counts too.
          {/if}
        </p>
      </div>
    {:else if canton === null}
      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="text-sm">It depends on where you live.</p>
        <Button
          variant="outline"
          class="h-auto min-h-9 whitespace-normal max-sm:min-h-10"
          onclick={onEditProfile}
        >
          Add your canton
        </Button>
      </div>
    {:else}
      <p class="text-muted-foreground text-sm">Calculating.</p>
    {/if}
  </Card.Content>
</Card.Root>
