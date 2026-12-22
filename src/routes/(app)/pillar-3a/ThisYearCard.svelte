<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Progress } from "$lib/components/ui/progress";
  import Amount from "$lib/components/Amount.svelte";
  import { lateDecemberWarning, PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import { PILLAR_3A_DEDUCTION_LABELS } from "$lib/pillar-3a-types";
  import type { Pillar3aYearOverview } from "$lib/server/pillar3a";
  import { cn } from "$lib/utils";
  import ChevronDownIcon from "@lucide/svelte/icons/chevron-down";
  import CircleCheckIcon from "@lucide/svelte/icons/circle-check";
  import TriangleAlertIcon from "@lucide/svelte/icons/triangle-alert";
  import YearLimitForm from "./YearLimitForm.svelte";

  let {
    row,
    today,
    buyIn,
  }: {
    row: Pillar3aYearOverview;
    today: string;
    /** Earlier years whose gap can still be bought in. */
    buyIn: Pillar3aYearOverview[];
  } = $props();

  const currency = PILLAR_3A_CURRENCY;
  const needsIncome = $derived(
    row.deduction === "large" && row.earnedIncome === null,
  );
  // svelte-ignore state_referenced_locally
  let limitOpen = $state(needsIncome);

  const percent = $derived(
    row.limit > 0 ? Math.min(100, (row.ordinary / row.limit) * 100) : 0,
  );
  const late = $derived(row.gap > 0 && lateDecemberWarning(today) !== null);
  const limitHint = $derived(
    needsIncome
      ? "Enter your net earned income for the exact limit."
      : "Estimate: this year's limit is not published yet.",
  );
</script>

<Card.Root>
  <Card.Header class="grid-cols-1">
    {#if row.deduction === "none"}
      <Card.Title class="text-xl">No deduction in {row.year}</Card.Title>
    {:else if row.overLimit > 0}
      <p
        class="text-destructive flex items-center gap-2 text-3xl font-semibold tracking-tight"
      >
        <TriangleAlertIcon class="size-6 shrink-0" aria-hidden="true" />
        <span><Amount value={row.overLimit} {currency} /> too much</span>
      </p>
      <Card.Description>
        Over the {row.year} limit. The excess is not deductible.
      </Card.Description>
    {:else if row.gap > 0}
      <Card.Description>You can still pay in for {row.year}</Card.Description>
      <p class="text-3xl font-semibold tracking-tight">
        <Amount value={row.gap} {currency} />
      </p>
    {:else}
      <p class="flex items-center gap-2 text-2xl font-semibold tracking-tight">
        <CircleCheckIcon
          class="size-6 shrink-0 text-emerald-600 dark:text-emerald-400"
          aria-hidden="true"
        />
        {row.year} is paid in full
      </p>
    {/if}
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-2">
    {#if row.deduction !== "none"}
      <Progress
        value={percent}
        max={100}
        aria-label="Paid in for {row.year} against the limit"
        class={cn(
          "bg-muted",
          row.overLimit > 0 &&
            "[&_[data-slot=progress-indicator]]:bg-destructive",
        )}
      />
    {/if}
    <p class="text-muted-foreground text-sm">
      <Amount value={row.ordinary} {currency} class="text-foreground" /> paid in
      {#if row.deduction !== "none"}
        of <Amount value={row.limit} {currency} class="text-foreground" />
      {/if}{#if row.buyIn > 0}, plus
        <Amount value={row.buyIn} {currency} class="text-foreground" /> buy-in{/if}
    </p>
    {#if late}
      <p class="text-sm text-amber-700 dark:text-amber-400">
        A payment made now may only be credited next year.
      </p>
    {/if}
    {#if row.limitUnconfirmed}
      <p class="text-muted-foreground text-xs">{limitHint}</p>
    {/if}
    {#each buyIn as y (y.year)}
      <p class="text-sm">
        {y.year} still has a gap of <Amount value={y.gap} {currency} />. You can
        make it up with a buy-in.
      </p>
    {/each}

    <Collapsible.Root bind:open={limitOpen} class="grid gap-2 border-t pt-2">
      <Collapsible.Trigger
        class="hover:bg-muted/50 focus-visible:ring-ring/50 -mx-2 flex min-h-10 items-center justify-between gap-3 rounded-md px-2 text-start text-sm outline-none focus-visible:ring-[3px]"
      >
        <span class="text-muted-foreground min-w-0">
          {PILLAR_3A_DEDUCTION_LABELS[row.deduction]}
        </span>
        <span class="flex shrink-0 items-center gap-1">
          Change
          <ChevronDownIcon
            class={cn(
              "size-4 transition-transform motion-reduce:transition-none",
              limitOpen && "rotate-180",
            )}
            aria-hidden="true"
          />
        </span>
      </Collapsible.Trigger>
      <Collapsible.Content>
        <YearLimitForm {row} />
      </Collapsible.Content>
    </Collapsible.Root>
  </Card.Content>
</Card.Root>
