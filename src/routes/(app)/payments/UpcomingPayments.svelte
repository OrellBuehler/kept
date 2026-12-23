<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { resolve } from "$app/paths";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { PageData } from "./$types";

  const prefs = usePreferences();

  let {
    items,
    days,
  }: {
    items: PageData["upcoming"];
    days: number;
  } = $props();

  const PREVIEW = 5;

  let showAll = $state(false);
  const shown = $derived(showAll ? items : items.slice(0, PREVIEW));
  const next = $derived(items[0]);
</script>

{#if next}
  <details class="bg-card rounded-lg border">
    <summary
      class="hover:bg-muted/50 focus-visible:ring-ring/50 flex cursor-pointer list-none items-center gap-2 rounded-lg px-3 py-2.5 outline-none focus-visible:ring-[3px] [&::-webkit-details-marker]:hidden"
    >
      <FoldChevron />
      <span class="grid min-w-0 flex-1">
        <span class="text-sm font-medium">
          {items.length} upcoming in {days} days
        </span>
        <span class="text-muted-foreground flex min-w-0 gap-1 text-xs">
          <span class="truncate">
            Next: {prefs.date(next.date)}, {next.label}
          </span>
          <Amount
            value={next.amount}
            currency={next.currency}
            flow
            class="shrink-0"
          />
        </span>
      </span>
    </summary>
    <ul class="divide-y border-t">
      {#each shown as item, i (`${item.date}-${item.source}-${item.ref ?? i}-${item.accountId ?? ""}`)}
        <li class="flex items-center gap-3 px-3 py-2">
          <span class="grid min-w-0 flex-1">
            {#if item.source === "bill" && item.ref}
              <a
                href={resolve("/(app)/bills/[id]", { id: item.ref })}
                class="focus-visible:ring-ring/50 truncate rounded-sm text-sm font-medium underline-offset-2 outline-none hover:underline focus-visible:ring-[3px]"
              >
                {item.label}
              </a>
            {:else if item.source === "recurring" && item.ref}
              <a
                href="{resolve('/(app)/recurring')}#series-{item.ref}"
                class="focus-visible:ring-ring/50 truncate rounded-sm text-sm font-medium underline-offset-2 outline-none hover:underline focus-visible:ring-[3px]"
              >
                {item.label}
              </a>
            {:else}
              <span class="truncate text-sm font-medium">{item.label}</span>
            {/if}
            <span class="text-muted-foreground truncate text-xs">
              {[
                prefs.date(item.date),
                item.source === "bill"
                  ? "Bill"
                  : item.source === "recurring"
                    ? "Recurring"
                    : "Planned",
                item.accountName,
              ]
                .filter(Boolean)
                .join(" · ")}
            </span>
          </span>
          <Amount
            value={item.amount}
            currency={item.currency}
            flow
            class="shrink-0 text-sm"
          />
        </li>
      {/each}
    </ul>
    {#if items.length > PREVIEW}
      <div class="border-t p-2">
        <Button variant="ghost" onclick={() => (showAll = !showAll)}>
          {showAll ? "Show fewer" : `Show all ${items.length}`}
        </Button>
      </div>
    {/if}
  </details>
{/if}
