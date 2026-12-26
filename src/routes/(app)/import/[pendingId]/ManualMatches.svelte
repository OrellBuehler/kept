<script lang="ts">
  import type { SvelteSet } from "svelte/reactivity";
  import Amount from "$lib/components/Amount.svelte";
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { ManualMatch } from "$lib/server/imports";
  import { paymentTitle } from "../../payments/payment-rows";

  const SHOWN = 5;

  const prefs = usePreferences();

  let {
    matches,
    separate,
  }: {
    matches: ManualMatch[];
    /** Ids of the payments added by hand that are not the one in the file. */
    separate: SvelteSet<string>;
  } = $props();

  const rest = $derived(matches.slice(SHOWN));
</script>

{#snippet list(items: ManualMatch[])}
  <ul class="divide-y">
    {#each items as { index, tx, manual } (index)}
      <li>
        <label
          class="hover:bg-muted/50 flex cursor-pointer items-center gap-3 px-3 py-2.5 text-sm"
        >
          <input
            type="checkbox"
            class="accent-primary size-4 shrink-0"
            checked={!separate.has(manual.id)}
            onchange={(e) => {
              if (e.currentTarget.checked) separate.delete(manual.id);
              else separate.add(manual.id);
            }}
          />
          <span class="grid min-w-0 flex-1">
            <span class="truncate font-medium">{paymentTitle(manual)}</span>
            <span class="text-muted-foreground text-xs">
              Added for {prefs.date(manual.bookingDate)}
            </span>
            <span class="text-muted-foreground text-xs break-words">
              In the file: {paymentTitle(tx)}, {prefs.date(tx.bookingDate)}
            </span>
          </span>
          <Amount value={tx.amount} currency={tx.currency} flow />
        </label>
      </li>
    {/each}
  </ul>
{/snippet}

<section
  class="grid grid-cols-[minmax(0,1fr)] gap-2"
  aria-labelledby="manual-matches"
>
  <div class="grid gap-1">
    <h2 id="manual-matches" class="font-medium">You already added these</h2>
    <p class="text-muted-foreground text-sm">
      They are not added again. The date and text become the bank’s; category,
      note and links stay. Untick one that is a different payment.
    </p>
  </div>
  <div class="rounded-lg border">
    {@render list(matches.slice(0, SHOWN))}
    {#if rest.length > 0}
      <details class="border-t">
        <summary
          class="focus-visible:ring-ring/50 flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-3 text-sm font-medium outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
        >
          <FoldChevron />
          Show {rest.length} more
        </summary>
        <div class="border-t">{@render list(rest)}</div>
      </details>
    {/if}
  </div>
</section>
