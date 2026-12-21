<script lang="ts">
  import { resolve } from "$app/paths";
  import FileTextIcon from "@lucide/svelte/icons/file-text";
  import Amount from "$lib/components/Amount.svelte";
  import BillStatusBadge from "$lib/components/bills/BillStatusBadge.svelte";
  import { KIND_LABELS, dueHint } from "$lib/bill-display";

  import type { BillWithStatus } from "$lib/server/bills/status";
  import { cn } from "$lib/utils";
  import { usePreferences } from "$lib/preferences.svelte";

  const prefs = usePreferences();

  let { bill, note }: { bill: BillWithStatus; note?: string } = $props();

  const hint = $derived(dueHint(bill));
  const showRemaining = $derived(
    bill.remaining !== null &&
      bill.amount !== null &&
      bill.status === "partially_paid",
  );
  const refundDue = $derived(
    bill.status === "credit_due" || bill.status === "overpaid",
  );
</script>

<li>
  <a
    href={resolve("/(app)/bills/[id]", { id: bill.id })}
    class={cn(
      "hover:bg-muted/50 focus-visible:ring-ring/50 flex items-start justify-between gap-4 border-s-4 border-transparent p-4 outline-none focus-visible:ring-[3px]",
      bill.overdue && "border-s-destructive",
    )}
  >
    <div class="grid min-w-0 gap-1">
      <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span class="min-w-0 font-medium break-words">
          {bill.creditorName ?? "Unnamed bill"}
        </span>
        {#if bill.status !== "open"}
          <BillStatusBadge status={bill.status} />
        {/if}
        {#if bill.kind === "credit_note" && bill.status !== "credit_due"}
          <span class="text-muted-foreground text-xs">
            {KIND_LABELS.credit_note}
          </span>
        {/if}
        {#if bill.documentId}
          <FileTextIcon
            class="text-muted-foreground size-4 shrink-0"
            aria-hidden="true"
          />
          <span class="sr-only">PDF attached</span>
        {/if}
      </div>
      <span class="text-muted-foreground text-xs">
        {bill.dueDate ? `Due ${prefs.date(bill.dueDate)}` : "No due date"}
        {#if hint}
          <span
            class={cn(
              "ms-1 font-medium",
              bill.overdue ? "text-destructive" : "text-foreground",
            )}
          >
            · {hint}
          </span>
        {/if}
        {#if bill.invoiceNumber}
          <span class="ms-1 max-sm:hidden">· No. {bill.invoiceNumber}</span>
        {/if}
      </span>
      {#if note}
        <span
          class="text-xs font-medium text-emerald-700 dark:text-emerald-400"
        >
          {note}
        </span>
      {/if}
    </div>
    <div class="grid shrink-0 justify-items-end gap-0.5 text-end">
      {#if bill.amount !== null}
        <Amount
          value={bill.amount}
          currency={bill.currency}
          class="text-base font-semibold sm:text-lg"
        />
      {:else}
        <span class="text-muted-foreground text-sm">No fixed amount</span>
      {/if}
      {#if showRemaining && bill.remaining !== null}
        <span class="text-muted-foreground text-xs tabular-nums">
          <Amount
            value={bill.remaining}
            currency={bill.currency}
            class="text-xs"
          /> left
        </span>
      {:else if refundDue && bill.remaining !== null}
        <span class="text-muted-foreground text-xs">to come back</span>
      {/if}
    </div>
  </a>
</li>
