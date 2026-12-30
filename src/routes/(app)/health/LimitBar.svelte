<script lang="ts">
  import Amount from "$lib/components/Amount.svelte";
  import { HEALTH_CURRENCY } from "$lib/health";
  import type { Meter } from "./types";

  let { label, meter }: { label: string; meter: Meter } = $props();

  const uid = $props.id();
  const currency = HEALTH_CURRENCY;
  const share = (value: number) =>
    meter.limit > 0 ? Math.min(100, (value / meter.limit) * 100) : 0;
  const open = $derived(meter.expected > meter.used);
</script>

<div class="grid grid-cols-[minmax(0,1fr)] gap-1.5">
  <div class="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
    <span id="{uid}-label">{label}</span>
    <span class="text-muted-foreground">
      <Amount value={meter.expected} {currency} class="text-foreground" />
      of <Amount value={meter.limit} {currency} />
    </span>
  </div>
  <div
    role="progressbar"
    aria-labelledby="{uid}-label"
    aria-valuemin={0}
    aria-valuemax={100}
    aria-valuenow={Math.round(share(meter.expected))}
    class="bg-muted relative h-2 overflow-hidden rounded-full"
  >
    <div
      class="bg-primary/40 absolute inset-y-0 start-0"
      style:width="{share(meter.expected)}%"
    ></div>
    <div
      class="bg-primary absolute inset-y-0 start-0"
      style:width="{share(meter.used)}%"
    ></div>
  </div>
  {#if open}
    <p class="text-muted-foreground text-xs">
      <Amount value={meter.used} {currency} /> settled, the rest is an estimate
    </p>
  {/if}
</div>
