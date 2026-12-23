<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import { Button } from "$lib/components/ui/button";
  import Amount from "$lib/components/Amount.svelte";
  import { minor } from "$lib/money";
  import { PENSION_CURRENCY } from "$lib/pension";
  import type {
    PensionPageData,
    PensionProjectionView,
    PensionWarning,
  } from "$lib/pension-types";
  import { cn } from "$lib/utils";
  import { barOf, gapOf, partsOf, rangeOf, roundToTen } from "./view";
  import { PENSION_WARNING_TEXTS } from "./texts";

  let {
    projection,
    missing,
    reached,
    spending,
    warnings,
    problem,
    onAddCertificate,
    onEditProfile,
  }: {
    projection: PensionProjectionView | null;
    missing: PensionPageData["missing"];
    /** 65 is reached: there is nothing left to plan. */
    reached: boolean;
    spending: PensionPageData["spending"];
    /** The warnings that have no "What if" to stand under. */
    warnings: PensionWarning[];
    /** Numbers of a counted certificate do not fit together. */
    problem: boolean;
    onAddCertificate: () => void;
    onEditProfile: () => void;
  } = $props();

  const currency = PENSION_CURRENCY;

  const phases = $derived(projection?.phases ?? []);
  const last = $derived(phases.at(-1));
  /** A total of nothing is no result. */
  const estimate = $derived(
    !reached && last !== undefined && roundToTen(last.total) > 0,
  );
  const parts = $derived(last ? partsOf(last) : []);
  const range = $derived(last ? rangeOf(last) : null);
  const several = $derived(phases.length > 1);

  // Without the pension fund a gap would say nothing about the real one.
  const compare = $derived(missing.length === 0 ? spending : null);
  const spent = $derived(
    compare && (compare.own ? compare.monthly : roundToTen(compare.monthly)),
  );
  const bar = $derived(barOf(parts, spent));
  const gaps = $derived(
    compare
      ? phases.map((phase) => ({
          fromAge: phase.fromAge,
          ...gapOf(phase.total, compare.monthly),
        }))
      : [],
  );

  const TODOS: Record<PensionPageData["missing"][number], string> = {
    certificate: "Add your pension certificate",
    birthMonth: "Add your birth month",
    ahv: "Add your AHV pension",
  };
</script>

{#snippet todo(item: PensionPageData["missing"][number])}
  <Button
    variant={item === missing[0] ? "default" : "outline"}
    class="h-auto min-h-9 whitespace-normal max-sm:min-h-10"
    onclick={item === "certificate" ? onAddCertificate : onEditProfile}
  >
    {TODOS[item]}
  </Button>
{/snippet}

<Card.Root class="gap-3">
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    {#if reached}
      <p>This page plans ahead until 65.</p>
    {:else if estimate}
      <div class="grid gap-1" aria-live="polite" aria-atomic="true">
        <h2
          class={cn(
            "grid gap-1 font-semibold tracking-tight text-balance",
            several ? "text-xl" : "text-2xl md:text-3xl",
          )}
        >
          {#each phases as phase (phase.from)}
            <span>
              From {phase.fromAge}: about
              <Amount value={roundToTen(phase.total)} {currency} whole /> a month
            </span>
          {/each}
        </h2>
        <p class="text-muted-foreground text-sm">
          Before tax.
          {#if range}
            {#if several}From {last!.fromAge}:{/if}
            <Amount value={range.low} {currency} whole /> to
            <Amount value={range.high} {currency} whole />, depending on the
            interest your fund pays.
          {/if}
        </p>
        {#if problem}
          <p class="text-destructive text-sm">
            Some numbers on your certificate do not fit together, so this can be
            off. See below.
          </p>
        {/if}
      </div>

      <div class="grid gap-3">
        <p class={several ? "text-muted-foreground text-sm" : "sr-only"}>
          {several
            ? `From ${last!.fromAge}, by source:`
            : "A month, by source:"}
        </p>
        <div class="relative" aria-hidden="true">
          <div class="bg-muted flex h-4 overflow-hidden rounded-full">
            {#each bar.segments as s (s.key)}
              <div
                class={cn("border-card not-first:border-l-2", s.color)}
                style="width: {s.width}%"
              ></div>
            {/each}
          </div>
          {#if bar.marker !== null}
            <div
              class="bg-foreground absolute -top-1 -bottom-1 w-0.5 -translate-x-1/2 rounded-full"
              style="left: min({bar.marker}%, 100% - 1px)"
            ></div>
          {/if}
        </div>

        <ul class="grid gap-x-8 gap-y-1 text-sm sm:grid-cols-2">
          {#each parts as p (p.key)}
            <li class="flex items-center gap-2">
              <span
                class={cn("size-2.5 shrink-0 rounded-[3px]", p.color)}
                aria-hidden="true"
              ></span>
              <span class="min-w-0 flex-1">{p.label}</span>
              <Amount value={p.amount} {currency} whole />
            </li>
          {/each}
        </ul>

        {#if compare && spent !== null}
          <p class="flex items-start gap-2 text-sm">
            <span
              class="bg-foreground mx-1 mt-0.5 h-4 w-0.5 shrink-0 rounded-full"
              aria-hidden="true"
            ></span>
            <span>
              {compare.own ? "You expect to spend" : "You spend about"}
              <Amount value={spent} {currency} whole />
              a month.
              {#each gaps as gap (gap.fromAge)}
                {@const from = several ? `From ${gap.fromAge}` : null}
                <span class={cn(several && "block")}>
                  {#if gap.kind === "same"}
                    {from ? `${from} it` : "That"} is about the same.
                  {:else}
                    {from ? `${from} about` : "About"}
                    <Amount value={gap.amount} {currency} whole />
                    {gap.kind === "more" ? "is missing." : "is left over."}
                  {/if}
                </span>
              {/each}
            </span>
          </p>
        {/if}

        {#if projection && projection.lumpSum > 0}
          <p class="text-muted-foreground text-sm">
            The pension fund pays about
            <Amount
              value={minor(Math.round(projection.lumpSum / 10_000) * 10_000)}
              {currency}
              whole
            />
            once. It is counted here spread to age 90.
          </p>
        {/if}
      </div>

      {#if missing.includes("certificate")}
        <div
          class="flex flex-wrap items-center justify-between gap-2 border-t pt-4"
        >
          <p class="text-sm">Your pension fund is not in this yet.</p>
          {@render todo("certificate")}
        </div>
      {/if}
    {:else if missing.length > 0}
      <h2 class="text-lg font-semibold">Still missing for your estimate</h2>
      <ul class="flex flex-wrap gap-2">
        {#each missing as item (item)}
          <li class="max-sm:grid max-sm:w-full">{@render todo(item)}</li>
        {/each}
      </ul>
    {:else}
      <p>There is nothing to estimate yet.</p>
    {/if}

    {#each warnings as code (code)}
      <p class="text-muted-foreground text-sm">{PENSION_WARNING_TEXTS[code]}</p>
    {/each}
  </Card.Content>
</Card.Root>
