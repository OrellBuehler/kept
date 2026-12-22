<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import Amount from "$lib/components/Amount.svelte";
  import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import type { Pillar3aYearOverview } from "$lib/server/pillar3a";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import YearLimitForm from "./YearLimitForm.svelte";

  let { years }: { years: Pillar3aYearOverview[] } = $props();

  const currency = PILLAR_3A_CURRENCY;
  let open = $state<Record<number, boolean>>({});
</script>

<Card.Root>
  <Card.Header>
    <Card.Title>Earlier years</Card.Title>
  </Card.Header>
  <Card.Content>
    <ul class="divide-y">
      {#each years as row (row.year)}
        <li>
          <Collapsible.Root
            bind:open={
              () => open[row.year] ?? false, (v) => (open[row.year] = v)
            }
          >
            <Collapsible.Trigger
              class="hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-12 w-[calc(100%+1rem)] items-center gap-3 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
            >
              <span class="font-semibold tabular-nums">{row.year}</span>
              <span
                class="flex min-w-0 flex-1 items-center justify-end gap-1.5"
              >
                {#if row.deduction === "none"}
                  <span class="text-muted-foreground text-end">
                    No deduction{#if row.ordinary > 0}, <Amount
                        value={row.ordinary}
                        {currency}
                      /> paid in{/if}
                  </span>
                {:else if row.overLimit > 0}
                  <TriangleAlertIcon
                    class="text-destructive size-4 shrink-0"
                    aria-hidden="true"
                  />
                  <span class="text-destructive">Over the limit</span>
                {:else if row.closedBy}
                  <CircleCheckIcon
                    class="size-4 shrink-0 text-emerald-600 dark:text-emerald-400"
                    aria-hidden="true"
                  />
                  Bought in
                {:else if row.gap > 0}
                  <span class="text-muted-foreground text-end">
                    <Amount value={row.gap} {currency} /> not paid in
                  </span>
                {:else}
                  <CircleCheckIcon
                    class="size-4 shrink-0 text-emerald-600 dark:text-emerald-400"
                    aria-hidden="true"
                  />
                  Paid in full
                {/if}
              </span>
              <ChevronDownIcon
                class={cn(
                  "text-muted-foreground size-4 shrink-0 transition-transform motion-reduce:transition-none",
                  open[row.year] && "rotate-180",
                )}
                aria-hidden="true"
              />
            </Collapsible.Trigger>
            <Collapsible.Content>
              <div class="grid gap-3 pt-1 pb-3">
                <dl class="grid gap-1 text-sm">
                  <div class="flex justify-between gap-3">
                    <dt class="text-muted-foreground">Paid in</dt>
                    <dd>
                      <Amount value={row.ordinary} {currency} />
                      {#if row.deduction !== "none"}
                        of
                        <Amount value={row.limit} {currency} />
                      {/if}
                    </dd>
                  </div>
                  {#if row.buyIn > 0}
                    <div class="flex justify-between gap-3">
                      <dt class="text-muted-foreground">Buy-in made</dt>
                      <dd><Amount value={row.buyIn} {currency} /></dd>
                    </div>
                  {/if}
                  {#if row.overLimit > 0 && row.deduction !== "none"}
                    <div class="text-destructive flex justify-between gap-3">
                      <dt>Too much, not deductible</dt>
                      <dd><Amount value={row.overLimit} {currency} /></dd>
                    </div>
                  {/if}
                </dl>
                <YearLimitForm {row} />
              </div>
            </Collapsible.Content>
          </Collapsible.Root>
        </li>
      {/each}
    </ul>
  </Card.Content>
</Card.Root>
