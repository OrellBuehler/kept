<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { minor } from "$lib/money";
  import type { TaxBalance } from "$lib/server/tax/matching";
  import { cn } from "$lib/utils";

  let {
    balance,
    currency,
    hasStatement,
    class: className,
  }: {
    balance: TaxBalance;
    currency: string;
    /** Without the tax office's lines, only your own payments are known. */
    hasStatement: boolean;
    class?: string;
  } = $props();

  const open = $derived(
    hasStatement ? balance.remaining : balance.remainingByMe,
  );
</script>

{#if open === null}
  <span class={cn("text-muted-foreground", className)}>
    Final amount not known yet
  </span>
{:else if !hasStatement}
  <span class={className}>
    {#if open > 0}
      <Amount value={open} {currency} /> left after your payments
    {:else if open < 0}
      Your payments are <Amount value={minor(-open)} {currency} /> over the final
      amount
    {:else}
      Your payments cover the final amount
    {/if}
  </span>
  <span class="text-muted-foreground text-xs">
    Not confirmed by the tax office yet. Add its statement to check.
  </span>
{:else if open > 0}
  <span class={className}>
    <Amount value={open} {currency} /> still to pay
  </span>
{:else if open < 0}
  <span class={cn("text-emerald-700 dark:text-emerald-400", className)}>
    <Amount value={minor(-open)} {currency} /> to come back
  </span>
{:else}
  <span class={cn("text-emerald-700 dark:text-emerald-400", className)}>
    Settled
  </span>
{/if}
