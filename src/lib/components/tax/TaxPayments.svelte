<script lang="ts">
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import PencilIcon from "@lucide/svelte/icons/pencil";
  import PlusIcon from "@lucide/svelte/icons/plus";
  import Trash2Icon from "@lucide/svelte/icons/trash-2";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import XIcon from "@lucide/svelte/icons/x";
  import Amount from "$lib/components/Amount.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import { submitHandler } from "$lib/form-submit";
  import { usePreferences } from "$lib/preferences.svelte";
  import type {
    CreditLine,
    PaymentLine,
    Reconciliation,
    ReconciliationRow,
  } from "$lib/server/tax/tax";
  import { cn } from "$lib/utils";

  const prefs = usePreferences();

  let {
    reconciliation,
    onAddLine,
    onEditLine,
  }: {
    reconciliation: Reconciliation;
    onAddLine: () => void;
    onEditLine: (line: CreditLine) => void;
  } = $props();

  const year = $derived(reconciliation.year.year);
  const currency = $derived(reconciliation.year.currency);
  const rows = $derived(reconciliation.rows);
  const hasStatement = $derived(rows.some((r) => r.office));
  const payments = $derived(rows.flatMap((r) => (r.mine ? [r.mine] : [])));

  let rowError = $state("");
  const rowAction = submitHandler({
    setPending: () => {},
    setErrors: (e) => (rowError = e.form?.[0] ?? ""),
    knownFields: [],
  });

  const suggestionsFor = (row: ReconciliationRow) =>
    row.kind === "missing_mine" && row.office
      ? reconciliation.suggestions.filter((s) => s.creditId === row.office!.id)
      : [];
</script>

{#snippet mine(line: PaymentLine, showReference: boolean)}
  <div class="flex items-start gap-2">
    <div class="grid min-w-0 flex-1 gap-0.5">
      <span class="text-sm font-medium break-words">
        {line.label ?? "Payment"}
      </span>
      <span class="text-muted-foreground text-xs">
        {prefs.date(line.date)} ·
        {#if line.via === "bill" && line.billIds[0]}
          <a
            class="underline underline-offset-2"
            href={resolve("/(app)/bills/[id]", { id: line.billIds[0] })}
          >
            from its bill
          </a>
        {:else}
          <a
            class="underline underline-offset-2"
            href={resolve("/(app)/accounts/[id]", { id: line.accountId })}
          >
            tax year set on the payment
          </a>
        {/if}
      </span>
      {#if showReference && line.reference}
        <span class="text-muted-foreground truncate font-mono text-xs">
          {line.reference}
        </span>
      {/if}
    </div>
    <Amount value={line.amount} {currency} class="text-sm font-semibold" />
    {#if line.via === "tagged"}
      <form
        method="POST"
        action="?/untag"
        class="-my-2"
        use:enhance={rowAction}
      >
        <input type="hidden" name="transactionId" value={line.transactionId} />
        <Button
          type="submit"
          variant="ghost"
          size="icon"
          aria-label="Do not count this payment for {year}"
          title="Do not count for {year}"
        >
          <XIcon />
        </Button>
      </form>
    {/if}
  </div>
{/snippet}

{#snippet office(line: CreditLine, showReference: boolean)}
  <div class="flex items-start gap-2">
    <div class="grid min-w-0 flex-1 gap-0.5">
      <span class="text-sm font-medium break-words">
        {line.description ?? "Payment received"}
      </span>
      <span class="text-muted-foreground text-xs">{prefs.date(line.date)}</span>
      {#if showReference && line.reference}
        <span class="text-muted-foreground truncate font-mono text-xs">
          {line.reference}
        </span>
      {/if}
    </div>
    <Amount value={line.amount} {currency} class="text-sm font-semibold" />
    <div class="-my-2 flex">
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label="Edit this statement line"
        title="Edit statement line"
        onclick={() => onEditLine(line)}
      >
        <PencilIcon />
      </Button>
      <form method="POST" action="?/deleteCredit" use:enhance={rowAction}>
        <input type="hidden" name="creditId" value={line.id} />
        <Button
          type="submit"
          variant="ghost"
          size="icon"
          aria-label="Delete this statement line"
          title="Delete statement line"
        >
          <Trash2Icon />
        </Button>
      </form>
    </div>
  </div>
{/snippet}

{#snippet missing(text: string)}
  <p class="text-destructive flex items-center gap-1.5 text-sm font-medium">
    <TriangleAlertIcon class="size-4 shrink-0" aria-hidden="true" />
    {text}
  </p>
{/snippet}

{#if reconciliation.otherCurrencyLines > 0}
  <p class="text-muted-foreground text-sm">
    {reconciliation.otherCurrencyLines}
    {reconciliation.otherCurrencyLines === 1 ? "payment is" : "payments are"} in another
    currency than {currency} and not counted here.
  </p>
{/if}

<FormAlert message={rowError || undefined} />

{#if !hasStatement}
  <Card.Root>
    <Card.Header>
      <h2 class="text-base leading-none font-semibold">Your payments</h2>
    </Card.Header>
    <Card.Content>
      {#if payments.length === 0}
        <p class="text-muted-foreground text-sm">No payments for {year} yet.</p>
      {:else}
        <ul class="divide-y rounded-lg border">
          {#each payments as line (line.id)}
            <li class="p-3">{@render mine(line, false)}</li>
          {/each}
        </ul>
      {/if}
    </Card.Content>
  </Card.Root>

  <Card.Root>
    <Card.Header>
      <h2 class="text-base leading-snug font-semibold">
        Tax office's statement
      </h2>
    </Card.Header>
    <Card.Content class="grid gap-3">
      <p class="text-muted-foreground text-sm">
        The tax office's account statement lists the payments it received. Add
        its lines here to check that none is missing.
      </p>
      <Button variant="outline" class="w-full sm:w-fit" onclick={onAddLine}>
        <PlusIcon /> Add statement line
      </Button>
    </Card.Content>
  </Card.Root>
{:else}
  <Card.Root>
    <Card.Header>
      <h2 class="text-base leading-snug font-semibold">
        Your payments and the tax office's statement
      </h2>
    </Card.Header>
    <Card.Content class="grid gap-3">
      <ul class="grid gap-2">
        {#each rows as row (row.mine?.id ?? row.office?.id)}
          <li
            class={cn(
              "grid grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border p-3 sm:grid-cols-2",
              row.kind !== "matched" &&
                "border-destructive/40 bg-destructive/5",
            )}
          >
            <div class="grid min-w-0 content-start gap-1">
              <span class="text-muted-foreground text-xs">You</span>
              {#if row.mine}
                {@render mine(row.mine, row.kind !== "matched")}
              {:else}
                {@render missing("No payment of yours")}
              {/if}
            </div>
            <div class="grid min-w-0 content-start gap-1">
              <span class="text-muted-foreground text-xs">Tax office</span>
              {#if row.office}
                {@render office(row.office, row.kind !== "matched")}
              {:else}
                {@render missing("Not on the statement")}
              {/if}
            </div>

            {#if row.kind === "matched"}
              <span
                class="flex items-center gap-1 text-xs text-emerald-700 sm:col-span-2 dark:text-emerald-400"
              >
                <CircleCheckIcon class="size-3.5" aria-hidden="true" /> Matches
              </span>
            {:else if row.kind === "amount_mismatch"}
              <p class="text-destructive text-sm font-medium sm:col-span-2">
                Amounts differ by
                <Amount
                  value={row.difference}
                  {currency}
                  class="text-destructive"
                />
              </p>
            {/if}

            {#each suggestionsFor(row) as s (s.transactionId)}
              <div
                class="bg-background flex flex-wrap items-center justify-between gap-2 rounded-md border p-2 text-sm sm:col-span-2"
              >
                <span class="min-w-0">
                  Is it this one? {prefs.date(s.bookingDate)}
                  {#if s.label}· {s.label}{/if}
                  · <Amount value={s.amount} {currency} />
                </span>
                <form method="POST" action="?/tag" use:enhance={rowAction}>
                  <input
                    type="hidden"
                    name="transactionId"
                    value={s.transactionId}
                  />
                  <Button type="submit" size="sm" variant="secondary">
                    Yes, count it
                  </Button>
                </form>
              </div>
            {/each}
          </li>
        {/each}
      </ul>
      <Button variant="outline" class="w-full sm:w-fit" onclick={onAddLine}>
        <PlusIcon /> Add statement line
      </Button>
    </Card.Content>
  </Card.Root>
{/if}
