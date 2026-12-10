<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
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

  let open = $state(true);
  let showAll = $state(false);
  const shown = $derived(showAll ? items : items.slice(0, PREVIEW));
</script>

{#snippet sourceBadge(source: string, class_: string)}
  <Badge variant={source === "bill" ? "outline" : "secondary"} class={class_}>
    {source === "bill" ? "Bill" : "Planned"}
  </Badge>
{/snippet}

{#if items.length > 0}
  <Collapsible.Root bind:open class="rounded-lg border">
    <Collapsible.Trigger
      class="hover:bg-muted/50 focus-visible:ring-ring/50 flex w-full items-center justify-between gap-3 rounded-lg p-3 text-start outline-none focus-visible:ring-[3px]"
    >
      <span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <span class="font-medium">Upcoming</span>
        <span class="text-muted-foreground text-sm">
          {items.length}
          {items.length === 1 ? "payment" : "payments"} expected in the next {days}
          days
        </span>
      </span>
      <ChevronDownIcon
        class="text-muted-foreground size-4 shrink-0 transition-transform {open
          ? 'rotate-180'
          : ''}"
        aria-hidden="true"
      />
    </Collapsible.Trigger>
    <Collapsible.Content>
      <ul class="divide-y border-t">
        {#each shown as item, i (`${item.date}-${item.source}-${item.ref ?? i}-${item.accountId ?? ""}`)}
          <li class="flex items-center gap-3 px-3 py-2 text-sm">
            <span
              class="text-muted-foreground w-20 shrink-0 text-xs tabular-nums sm:w-24 sm:text-sm"
            >
              {prefs.date(item.date)}
            </span>
            <span class="min-w-0 flex-1">
              {#if item.source === "bill" && item.ref}
                <a
                  href={resolve("/(app)/bills/[id]", { id: item.ref })}
                  class="focus-visible:ring-ring/50 block rounded-sm font-medium underline-offset-2 outline-none hover:underline focus-visible:ring-[3px] sm:truncate"
                >
                  {item.label}
                </a>
              {:else}
                <span class="block font-medium sm:truncate">{item.label}</span>
              {/if}
              {#if item.accountName}
                <span class="text-muted-foreground block truncate text-xs">
                  {item.accountName}
                </span>
              {/if}
            </span>
            {@render sourceBadge(item.source, "hidden sm:inline-flex")}
            <span class="shrink-0 text-end">
              <Amount value={item.amount} currency={item.currency} flow />
              {@render sourceBadge(item.source, "mt-0.5 flex sm:hidden")}
            </span>
          </li>
        {/each}
      </ul>
      {#if items.length > PREVIEW}
        <div class="border-t p-2">
          <Button
            variant="ghost"
            size="sm"
            onclick={() => (showAll = !showAll)}
          >
            {showAll ? "Show fewer" : `Show all ${items.length}`}
          </Button>
        </div>
      {/if}
    </Collapsible.Content>
  </Collapsible.Root>
{/if}
