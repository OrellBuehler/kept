<script lang="ts">
  import { resolve } from "$app/paths";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { formatReturn, PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import { usePreferences } from "$lib/preferences.svelte";
  import type { Pillar3aPortfolioOverview } from "$lib/server/pillar3a";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import LockIcon from "@lucide/svelte/icons/lock";

  let {
    portfolio: p,
    showValue,
  }: { portfolio: Pillar3aPortfolioOverview; showValue: boolean } = $props();

  const prefs = usePreferences();
  const currency = PILLAR_3A_CURRENCY;
  let open = $state(false);
</script>

<li class="py-1">
  <Collapsible.Root bind:open>
    <div class="flex items-center gap-2">
      <div class="min-w-0 flex-1 py-1">
        <a
          href={resolve("/(app)/accounts/[id]", { id: p.accountId })}
          class="font-medium break-words underline-offset-4 hover:underline"
        >
          {p.name}
        </a>
        {#if p.closedOn}
          <p class="text-muted-foreground flex items-center gap-1 text-xs">
            <LockIcon class="size-3 shrink-0" /> Closed {prefs.date(p.closedOn)}
          </p>
        {:else if p.strategy}
          <p class="text-muted-foreground text-xs break-words">{p.strategy}</p>
        {/if}
      </div>
      <div class="shrink-0 text-end text-sm">
        {#if p.latestValue === null}
          <span class="text-muted-foreground">No value yet</span>
        {:else if showValue}
          <Amount value={p.latestValue} {currency} />
        {/if}
        {#if p.returnBps !== null}
          <p class="text-muted-foreground text-xs tabular-nums">
            {formatReturn(p.returnBps, prefs.locale)}
          </p>
        {/if}
      </div>
      <Collapsible.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon"
            class="-me-2"
            aria-label="Details of {p.name}"
          >
            <ChevronDownIcon
              class={cn(
                "transition-transform motion-reduce:transition-none",
                open && "rotate-180",
              )}
            />
          </Button>
        {/snippet}
      </Collapsible.Trigger>
    </div>
    <Collapsible.Content>
      <dl class="bg-muted/50 grid gap-1 rounded-md p-3 text-sm">
        <div class="flex justify-between gap-3">
          <dt class="text-muted-foreground">Account</dt>
          <dd class="min-w-0 text-end break-words">{p.accountName}</dd>
        </div>
        {#if p.latestValue !== null}
          <div class="flex justify-between gap-3">
            <dt class="text-muted-foreground">
              Value{p.latestValueDate
                ? `, ${prefs.date(p.latestValueDate)}`
                : ""}
            </dt>
            <dd><Amount value={p.latestValue} {currency} /></dd>
          </div>
        {/if}
        <div class="flex justify-between gap-3">
          <dt class="text-muted-foreground">Paid in</dt>
          <dd><Amount value={p.contributed} {currency} /></dd>
        </div>
        {#if p.reportedGain !== null}
          <div class="flex justify-between gap-3">
            <dt class="text-muted-foreground">Gain, as reported</dt>
            <dd><Amount value={p.reportedGain} {currency} flow /></dd>
          </div>
        {:else if p.gain !== null}
          <div class="flex justify-between gap-3">
            <dt class="text-muted-foreground">Gain</dt>
            <dd><Amount value={p.gain} {currency} flow /></dd>
          </div>
        {/if}
        <p class="text-muted-foreground text-xs">
          Values are entered by hand on the
          <a
            href={resolve("/(app)/accounts/[id]", { id: p.accountId })}
            class="text-foreground underline underline-offset-2"
          >
            account page
          </a>.
        </p>
      </dl>
    </Collapsible.Content>
  </Collapsible.Root>
</li>
