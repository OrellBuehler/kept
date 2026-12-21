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
    /** Without the tax office's lines, what is open can only come from your own payments. */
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
