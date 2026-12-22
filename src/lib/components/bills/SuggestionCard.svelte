<script lang="ts">
  import { enhance } from "$app/forms";
  import type { SubmitFunction } from "$app/forms";
  import { tick } from "svelte";
  import { resolve } from "$app/paths";
  import LinkIcon from "@lucide/svelte/icons/link";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import XIcon from "@lucide/svelte/icons/x";
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import { minorToSignedInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";

  import { minor, type Minor } from "$lib/money";
  import type { SuggestionView } from "$lib/server/bills/suggestions";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let {
    suggestions,
    confirmAction,
    dismissAction,
    showBill = true,
    includeBillId = true,
    confirmVariant = "default",
    billRemaining = null,
    onAnswered,
  }: {
    /** One payment and every bill it is suggested for. */
    suggestions: SuggestionView[];
    confirmAction: string;
    dismissAction: string;
    /** Show the bill side; off on the bill's own page. */
    showBill?: boolean;
    /** The overview actions need the bill id; the bill page actions do not. */
    includeBillId?: boolean;
    confirmVariant?: "default" | "secondary" | "outline";
    /** What is still to pay on the bill, to point out a part payment. */
    billRemaining?: Minor | null;
    /** After a yes or no, once the page shows it: the pressed button is gone. */
    onAnswered?: () => void;
  } = $props();

  let pending = $state<string | null>(null);
  let errors = $state<NonNullable<FormErrors>>({});

  const tx = $derived(suggestions[0]!.transaction);
  const several = $derived(suggestions.length > 1);
  const sameBillTwice = $derived(
    suggestions.some((a, i) =>
      suggestions.some(
        (b, j) =>
          i < j &&
          a.bill.creditorName === b.bill.creditorName &&
          a.bill.amount === b.bill.amount &&
          a.bill.currency === b.bill.currency,
      ),
    ),
  );
  const known = ["amount", "billId", "transactionId"];
  const messages = $derived(Object.values(errors).flat());

  function answering(submit: SubmitFunction): SubmitFunction {
    return (input) => {
      const prepared = submit(input);
      const done = onAnswered;
      return async (event) => {
        const finish = await prepared;
        await finish?.(event);
        if (event.result.type !== "success") return;
        await tick();
        done?.();
      };
    };
  }

  function notes(s: SuggestionView): string[] {
    const out: string[] = [];
    if (s.amount < 0) out.push("This is a refund for the bill.");
    if (s.ibanMismatch) {
      out.push("The payment went to a different account than the bill names.");
    }
    if (s.otherPayments > 0) {
      out.push(
        "Other payments fit this bill too. Link each one that paid it, such as instalments.",
      );
    }
    return out;
  }
</script>

{#snippet actions(s: SuggestionView)}
  <div class="flex flex-wrap gap-2">
    <form
      method="POST"
      action={confirmAction}
      use:enhance={answering(
        submitHandler({
          setPending: (v) => (pending = v ? `link:${s.billId}` : null),
          setErrors: (e) => (errors = e),
          knownFields: known,
          successMessage: "Payment linked to the bill",
        }),
      )}
    >
      {#if includeBillId}
        <input type="hidden" name="billId" value={s.bill.id} />
      {/if}
      <input type="hidden" name="transactionId" value={tx.id} />
      <input
        type="hidden"
        name="amount"
        value={minorToSignedInput(s.amount, s.bill.currency)}
      />
      <Button
        type="submit"
        variant={confirmVariant}
        disabled={pending !== null}
      >
        {#if pending === `link:${s.billId}`}<Spinner />{:else}<LinkIcon />{/if}
        {several ? "It paid this one" : "Yes, link it"}
      </Button>
    </form>
    <form
      method="POST"
      action={dismissAction}
      use:enhance={answering(
        submitHandler({
          setPending: (v) => (pending = v ? `no:${s.billId}` : null),
          setErrors: (e) => (errors = e),
          knownFields: known,
        }),
      )}
    >
      {#if includeBillId}
        <input type="hidden" name="billId" value={s.bill.id} />
      {/if}
      <input type="hidden" name="transactionId" value={tx.id} />
      <Button type="submit" variant="ghost" disabled={pending !== null}>
        {#if pending === `no:${s.billId}`}<Spinner />{:else}<XIcon />{/if}
        {several ? "Not this one" : "No"}
      </Button>
    </form>
  </div>
{/snippet}

<li class="grid gap-3 p-4">
  <div class="grid gap-0.5 text-sm">
    <div class="flex items-start justify-between gap-3">
      <span class="min-w-0 font-medium break-words">
        {tx.counterpartyName ?? tx.description ?? "Payment"}
      </span>
      <Amount
        value={tx.amount}
        currency={tx.currency}
        flow
        class="font-semibold"
      />
    </div>
    <span class="text-muted-foreground text-xs">
      {prefs.date(tx.bookingDate)} · {tx.accountName}
    </span>
  </div>

  {#if showBill}
    <div class="grid gap-2">
      {#if several}
        <p class="text-muted-foreground text-xs">
          Fits {suggestions.length} of your bills. Which one did it pay?
        </p>
      {/if}
      {#if sameBillTwice}
        <p class="text-muted-foreground flex items-start gap-1.5 text-xs">
          <TriangleAlertIcon
            class="mt-0.5 size-3.5 shrink-0 text-amber-600 dark:text-amber-400"
            aria-hidden="true"
          />
          These look like the same bill entered twice. Link the payment to one of
          them, then open the other and delete it.
        </p>
      {/if}
      <ul class="grid gap-2">
        {#each suggestions as s (s.billId)}
          <li
            class="bg-muted/40 flex flex-wrap items-center justify-between gap-3 rounded-md border p-3"
          >
            <div class="grid min-w-0 gap-0.5 text-sm">
              <a
                href={resolve("/(app)/bills/[id]", { id: s.bill.id })}
                class="truncate font-medium underline underline-offset-2"
              >
                {s.bill.creditorName ?? "Unnamed bill"}
              </a>
              <span class="text-muted-foreground text-xs">
                {#if s.bill.amount !== null}
                  <Amount
                    value={s.bill.amount}
                    currency={s.bill.currency}
                    class="text-xs"
                  />
                {:else}
                  No fixed amount
                {/if}
                ·
                {s.bill.dueDate
                  ? `due ${prefs.date(s.bill.dueDate)}`
                  : "no due date"}
                {#if s.bill.invoiceNumber}
                  <span class="break-all">· No. {s.bill.invoiceNumber}</span>
                {/if}
              </span>
              <span class="text-muted-foreground text-xs">
                {s.rule === "reference"
                  ? "Same reference number as the payment."
                  : "Same IBAN and amount as the payment."}
                {#if s.amount !== Math.abs(tx.amount) || s.amount < 0}
                  <Amount
                    value={s.amount}
                    currency={s.bill.currency}
                    class="text-xs"
                  />
                  of the payment would count for this bill.
                {/if}
                {notes(s).join(" ")}
              </span>
            </div>
            {@render actions(s)}
          </li>
        {/each}
      </ul>
    </div>
  {:else}
    {#each suggestions as s (s.billId)}
      <p class="text-muted-foreground text-xs">
        {s.rule === "reference"
          ? "Same reference number as this bill."
          : "Same IBAN and amount as this bill."}
        {#if s.amount !== Math.abs(tx.amount) || s.amount < 0}
          <Amount value={s.amount} currency={s.bill.currency} class="text-xs" />
          of it would count for this bill.
        {/if}
        {notes(s).join(" ")}
        {#if billRemaining !== null && s.amount > 0 && s.amount < billRemaining}
          It pays part of it:
          <Amount
            value={minor(billRemaining - s.amount)}
            currency={s.bill.currency}
            class="text-xs"
          /> would stay open.
        {/if}
        {#if s.otherBills > 0}
          This payment also fits another of your bills.
        {/if}
      </p>
      {@render actions(s)}
    {/each}
  {/if}

  {#if messages.length}
    <p class="text-destructive text-sm" role="alert">{messages.join(" ")}</p>
  {/if}
</li>
