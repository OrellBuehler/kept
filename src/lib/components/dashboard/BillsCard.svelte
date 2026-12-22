<script lang="ts">
  import { resolve } from "$app/paths";
  import { cn } from "$lib/utils";
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { BillsSummary, UpcomingBill } from "$lib/server/dashboard";

  let { bills, class: className }: { bills: BillsSummary; class?: string } =
    $props();

  const prefs = usePreferences();

  const refund = $derived(bills.awaitingRefund);

  function due(bill: UpcomingBill) {
    if (bill.dueDate === null || bill.dueInDays === null) return "No due date";
    if (bill.dueInDays === 0) return "Due today";
    if (bill.dueInDays === 1) return "Due tomorrow";
    return `Due in ${bill.dueInDays} days, ${prefs.date(bill.dueDate)}`;
  }
</script>

<Card.Root class={cn("gap-3", className)}>
  <Card.Header>
    <Card.Title class="row-span-2 self-center">
      <h2>{bills.upcoming.length > 0 ? "Upcoming bills" : "Bills"}</h2>
    </Card.Title>
    <Card.Action class="self-center">
      <Button variant="ghost" size="sm" href={resolve("/(app)/bills")}>
        All bills
      </Button>
    </Card.Action>
  </Card.Header>
  <Card.Content>
    <ul class="divide-y">
      {#each bills.upcoming as bill (bill.id)}
        {@const amount = bill.remaining ?? bill.amount}
        <li>
          <a
            href={resolve("/(app)/bills/[id]", { id: bill.id })}
            class="hover:bg-accent focus-visible:ring-ring/50 -mx-2 flex min-h-11 items-center justify-between gap-3 rounded-md px-2 py-2 outline-none focus-visible:ring-[3px]"
          >
            <span class="min-w-0">
              <span class="block text-sm font-medium break-words">
                {bill.creditorName ?? "Unnamed bill"}
              </span>
              <span class="text-muted-foreground block text-xs">
                {due(bill)}
              </span>
            </span>
            {#if amount !== null}
              <Amount value={amount} currency={bill.currency} class="text-sm" />
            {:else}
              <span class="text-muted-foreground text-sm">No amount</span>
            {/if}
          </a>
        </li>
      {/each}
      {#if refund.count > 0}
        <li>
          <a
            href="{resolve('/(app)/bills')}?status=refund"
            class="hover:bg-accent focus-visible:ring-ring/50 -mx-2 flex min-h-11 items-center justify-between gap-3 rounded-md px-2 py-2 text-sm outline-none focus-visible:ring-[3px]"
          >
            <span class="min-w-0">
              {refund.count}
              {refund.count === 1 ? "bill" : "bills"} waiting for refund
            </span>
            <span class="flex flex-col items-end">
              {#each refund.totals as t (t.currency)}
                <Amount value={t.amount} currency={t.currency} />
              {/each}
            </span>
          </a>
        </li>
      {/if}
    </ul>
  </Card.Content>
</Card.Root>
