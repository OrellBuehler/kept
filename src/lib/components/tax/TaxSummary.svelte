<script lang="ts">
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import { minor } from "$lib/money";
  import type { Reconciliation } from "$lib/server/tax/tax";

  let {
    reconciliation,
    onEnterTotal,
  }: { reconciliation: Reconciliation; onEnterTotal: () => void } = $props();

  const year = $derived(reconciliation.year.year);
  const currency = $derived(reconciliation.year.currency);
  const balance = $derived(reconciliation.balance);
  const hasPayments = $derived(reconciliation.rows.some((r) => r.mine));
  const hasStatement = $derived(reconciliation.rows.some((r) => r.office));
  const differences = $derived(
    reconciliation.counts.amount_mismatch +
      reconciliation.counts.missing_office +
      reconciliation.counts.missing_mine,
  );
  /** Without the tax office's lines, only your own payments are known. */
  const open = $derived(
    hasStatement ? balance.remaining : balance.remainingByMe,
  );
</script>

<Card.Root>
  <Card.Content class="grid gap-4">
    <div class="grid gap-1.5">
      <h2 class="text-2xl font-semibold text-balance">
        {#if open === null}
          {#if hasPayments}
            You paid <Amount value={balance.paidByMe} {currency} /> for {year}
          {:else}
            No tax payments for {year} yet
          {/if}
        {:else if !hasStatement}
          {#if open > 0}
            <Amount value={open} {currency} /> left after your payments
          {:else if open < 0}
            Your payments are <Amount value={minor(-open)} {currency} /> over the
            final amount
          {:else}
            Your payments cover the final amount
          {/if}
        {:else if open > 0}
          <Amount value={open} {currency} /> is still to pay for {year}
        {:else if open < 0}
          <Amount value={minor(-open)} {currency} /> should come back to you for
          {year}
        {:else}
          Your {year} taxes are settled
        {/if}
      </h2>

      {#if hasStatement && differences > 0}
        <p class="text-destructive flex items-start gap-2 text-sm font-medium">
          <TriangleAlertIcon
            class="mt-0.5 size-4 shrink-0"
            aria-hidden="true"
          />
          <span>
            {differences}
            {differences === 1 ? "difference" : "differences"} between your payments
            and the tax office's statement.
          </span>
        </p>
      {:else if reconciliation.reconciled}
        <p
          class="flex items-start gap-2 text-sm font-medium text-emerald-700 dark:text-emerald-400"
        >
          <CircleCheckIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          The tax office counted all your payments.
        </p>
      {:else if !hasStatement && (hasPayments || open !== null)}
        <p class="text-muted-foreground text-sm">
          Not confirmed by the tax office yet. Add its statement to check.
        </p>
      {/if}

      {#if !hasPayments}
        <p class="text-muted-foreground text-sm">
          Set the tax year on your tax payments, or on their bills, to see them
          here.
        </p>
      {/if}

      {#if hasStatement && balance.remainingByMe !== null && balance.remainingByMe !== balance.remaining}
        <p class="text-muted-foreground text-sm">
          Going by your own payments,
          {#if balance.remainingByMe < 0}
            <Amount value={minor(-balance.remainingByMe)} {currency} /> would come
            back.
          {:else}
            <Amount value={balance.remainingByMe} {currency} /> would be open.
          {/if}
        </p>
      {/if}
    </div>

    <dl class="grid gap-2 border-t pt-4 text-sm sm:grid-cols-3 sm:gap-4">
      {#if open !== null || !hasPayments}
        <div
          class="flex justify-between gap-3 sm:grid sm:justify-start sm:gap-0.5"
        >
          <dt class="text-muted-foreground">You paid</dt>
          <dd class="font-semibold">
            <Amount value={balance.paidByMe} {currency} />
          </dd>
        </div>
      {/if}
      <div
        class="flex justify-between gap-3 sm:grid sm:justify-start sm:gap-0.5"
      >
        <dt class="text-muted-foreground">Tax office counted</dt>
        <dd class="font-semibold">
          {#if hasStatement}
            <Amount value={balance.creditedByOffice} {currency} />
          {:else}
            <span class="text-muted-foreground font-normal">Not entered</span>
          {/if}
        </dd>
      </div>
      <div
        class="flex justify-between gap-3 sm:grid sm:justify-start sm:gap-0.5"
      >
        <dt class="text-muted-foreground">Final tax amount</dt>
        <dd class="font-semibold">
          {#if balance.assessedTotal === null}
            <span class="text-muted-foreground font-normal">Not known yet</span>
          {:else}
            <Amount value={balance.assessedTotal} {currency} />
          {/if}
        </dd>
      </div>
    </dl>

    {#if balance.assessedTotal === null}
      <div class="grid gap-2">
        <p class="text-muted-foreground text-sm">
          The final tax amount is on the final tax bill (assessment). With it,
          Kept shows how much is left.
        </p>
        <Button
          variant="outline"
          class="w-full sm:w-fit"
          onclick={onEnterTotal}
        >
          Enter the final tax amount
        </Button>
      </div>
    {/if}
  </Card.Content>
</Card.Root>
