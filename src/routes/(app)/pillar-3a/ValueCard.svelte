<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import type { Pillar3aOverview } from "$lib/server/pillar3a";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import PortfolioRow from "./PortfolioRow.svelte";

  let {
    overview,
    accounts,
  }: {
    overview: Pillar3aOverview;
    accounts: { id: string; name: string }[];
  } = $props();

  const currency = PILLAR_3A_CURRENCY;
  let closedOpen = $state(false);

  const open = $derived(overview.portfolios.filter((p) => p.closedOn === null));
  const closed = $derived(
    overview.portfolios.filter((p) => p.closedOn !== null),
  );
</script>

<Card.Root>
  <Card.Header class="grid-cols-1">
    {#if overview.portfolios.length === 0}
      <Card.Title>Add your first portfolio</Card.Title>
      <Card.Description>
        Open your Pillar 3a account and add a portfolio. Payments and its value
        are tracked there.
      </Card.Description>
    {:else}
      <Card.Description>Value</Card.Description>
      <p class="text-3xl font-semibold tracking-tight">
        <Amount value={overview.totals.value} {currency} />
      </p>
      <p class="text-muted-foreground text-sm">
        Paid in
        <Amount
          value={overview.totals.contributed}
          {currency}
          class="text-muted-foreground"
        />, gain
        <Amount value={overview.totals.gain} {currency} flow />
      </p>
    {/if}
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-2">
    {#if overview.portfolios.length === 0}
      <div class="flex flex-wrap gap-2">
        {#each accounts as a (a.id)}
          <Button href={resolve("/(app)/accounts/[id]", { id: a.id })}>
            Open {a.name}
          </Button>
        {/each}
      </div>
    {:else}
      <ul class="divide-y border-t">
        {#each open as p (p.portfolioId)}
          <PortfolioRow portfolio={p} showValue={open.length > 1} />
        {/each}
      </ul>
      {#if closed.length > 0}
        <Collapsible.Root bind:open={closedOpen}>
          <Collapsible.Trigger
            class="text-muted-foreground hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 w-[calc(100%+1rem)] items-center justify-between gap-3 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
          >
            <span>
              {closed.length} closed
              {closed.length === 1 ? "portfolio" : "portfolios"}
            </span>
            <ChevronDownIcon
              class={cn(
                "size-4 shrink-0 transition-transform motion-reduce:transition-none",
                closedOpen && "rotate-180",
              )}
              aria-hidden="true"
            />
          </Collapsible.Trigger>
          <Collapsible.Content>
            <ul class="divide-y">
              {#each closed as p (p.portfolioId)}
                <PortfolioRow portfolio={p} showValue />
              {/each}
            </ul>
          </Collapsible.Content>
        </Collapsible.Root>
      {/if}
      <p class="text-muted-foreground text-xs">
        Locked until you withdraw it, and not taxed as wealth.
      </p>
    {/if}
  </Card.Content>
</Card.Root>
