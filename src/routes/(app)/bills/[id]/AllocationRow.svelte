<script lang="ts">
  import { enhance } from "$app/forms";
  import UnlinkIcon from "@lucide/svelte/icons/unlink";
  import Amount from "$lib/components/Amount.svelte";
  import { Button } from "$lib/components/ui/button";
  import { Spinner } from "$lib/components/ui/spinner";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";

  import type { AllocationView } from "$lib/server/bills/allocations";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let {
    allocation,
    currency,
  }: { allocation: AllocationView; currency: string } = $props();

  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  const tx = $derived(allocation.transaction);
  const messages = $derived(Object.values(errors).flat());
</script>

<li class="grid gap-1 p-3">
  <div class="flex items-center gap-1">
    <div class="grid min-w-0 flex-1 gap-0.5">
      <div class="flex items-start justify-between gap-2 text-sm">
        <span class="min-w-0 font-medium break-words">
          {tx.counterpartyName ?? tx.description ?? "Payment"}
        </span>
        <Amount value={allocation.amount} {currency} class="font-semibold" />
      </div>
      <span class="text-muted-foreground text-xs">
        {prefs.date(tx.bookingDate)} · {tx.accountName}
        {#if allocation.amount < 0}· refund{/if}
        {#if allocation.origin === "auto"}· linked automatically{/if}
      </span>
    </div>
    <form
      method="POST"
      action="?/removeAllocation"
      use:enhance={submitHandler({
        setPending: (v) => (pending = v),
        setErrors: (e) => (errors = e),
        knownFields: [],
        successMessage: "Payment unlinked",
      })}
    >
      <input type="hidden" name="allocationId" value={allocation.id} />
      <Button
        type="submit"
        variant="ghost"
        size="icon"
        aria-label="Unlink this payment from the bill"
        title="Unlink payment"
        disabled={pending}
      >
        {#if pending}<Spinner />{:else}<UnlinkIcon />{/if}
      </Button>
    </form>
  </div>
  {#if messages.length}
    <p class="text-destructive text-sm" role="alert">{messages.join(" ")}</p>
  {/if}
</li>
