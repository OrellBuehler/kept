<script lang="ts">
  import FoldChevron from "$lib/components/app/fold-chevron.svelte";
  import { enhance } from "$app/forms";
  import { resolve } from "$app/paths";
  import { SvelteSet } from "svelte/reactivity";
  import DownloadIcon from "@lucide/svelte/icons/download";
  import UndoIcon from "@lucide/svelte/icons/undo-2";
  import XIcon from "@lucide/svelte/icons/x";
  import Amount from "$lib/components/Amount.svelte";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import * as Card from "$lib/components/ui/card";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { Button } from "$lib/components/ui/button";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { submitHandler } from "$lib/form-submit";
  import type { Minor } from "$lib/money";
  import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import { usePreferences } from "$lib/preferences.svelte";
  import { DEDUCTION_LABELS, DEDUCTION_TYPES } from "$lib/tax-deductions";
  import type {
    DeductionMappingView,
    DeductionSummary,
  } from "$lib/server/tax/deductions";

  let {
    summary,
    mappings,
    pillar3a,
  }: {
    summary: DeductionSummary;
    mappings: DeductionMappingView[];
    pillar3a: {
      limit: Minor | null;
      limitUnconfirmed: boolean;
      ordinary: Minor;
      buyIn: Minor;
      excluded: Minor;
    } | null;
  } = $props();

  const prefs = usePreferences();

  let error = $state("");
  const action = submitHandler({
    setPending: () => {},
    setErrors: (e) => (error = e.form?.[0] ?? ""),
    knownFields: [],
  });

  const reportHref = $derived(
    `${resolve("/(app)/reports/[kind]", { kind: "tax-deductions" })}?year=${encodeURIComponent(String(summary.year))}`,
  );
  const mixedCurrencies = $derived(
    new Set(summary.totals.map((t) => t.currency)).size > 1,
  );
  const hasPillar3aGroup = $derived(
    summary.totals.some(
      (t) => t.type === "pillar_3a" && t.currency === PILLAR_3A_CURRENCY,
    ),
  );
  let toggled = $state<Record<string, boolean>>({});

  // Leaving out is per payment, so every line of a split one goes at once.
  const splitPayments = $derived.by(() => {
    const seen = new SvelteSet<string>();
    const out = new SvelteSet<string>();
    for (const line of [
      ...summary.totals.flatMap((t) => t.lines),
      ...summary.excluded,
    ]) {
      const id = line.transactionId;
      if (id === null) continue;
      // A part's key is `tx:<payment>:<part>`.
      if (seen.has(id) || line.key.split(":").length > 2) out.add(id);
      seen.add(id);
    }
    return out;
  });

  // svelte-ignore state_referenced_locally
  let mappingOpen = $state(summary.totals.length === 0);
</script>

{#snippet pillar3aNote()}
  {#if pillar3a}
    <p class="text-muted-foreground text-xs">
      Private retirement savings.
      {#if pillar3a.limit !== null}
        Limit <Amount
          value={pillar3a.limit}
          currency={PILLAR_3A_CURRENCY}
          class="text-xs"
        />{pillar3a.limitUnconfirmed ? " (estimate)" : ""}.
      {/if}
      Regular payments <Amount
        value={pillar3a.ordinary}
        currency={PILLAR_3A_CURRENCY}
        class="text-xs"
      />{#if pillar3a.buyIn !== 0}, catch-up payments <Amount
          value={pillar3a.buyIn}
          currency={PILLAR_3A_CURRENCY}
          class="text-xs"
        />{/if}{#if pillar3a.excluded !== 0}, excluded <Amount
          value={pillar3a.excluded}
          currency={PILLAR_3A_CURRENCY}
          class="text-xs"
        />{/if}.
      <a
        class="underline underline-offset-2"
        href={resolve("/(app)/pillar-3a")}
      >
        Open Pillar 3a
      </a>
    </p>
  {/if}
{/snippet}

<FormAlert message={error || undefined} />

<Card.Root>
  <Card.Header>
    <h2 class="text-base leading-snug font-semibold">
      Deductions {summary.year}
    </h2>
    <Card.Description>
      Spending you can usually subtract from your taxable income.
    </Card.Description>
    <Card.Action>
      <Button
        variant="outline"
        href={reportHref}
        aria-label="Deductions report as PDF"
        data-sveltekit-reload
        download
      >
        <DownloadIcon /> PDF
      </Button>
    </Card.Action>
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-3">
    {#if summary.totals.length === 0}
      <p class="text-muted-foreground text-sm">
        Nothing to deduct for {summary.year} yet. Choose below which of your categories
        count.
      </p>
    {:else}
      <ul class="divide-y rounded-lg border">
        {#each summary.totals as group (group.type + group.currency)}
          {@const key = group.type + group.currency}
          <li>
            <Collapsible.Root
              bind:open={
                () => toggled[key] ?? group.lines.some((l) => l.explicitYear),
                (open) => (toggled[key] = open)
              }
            >
              <Collapsible.Trigger
                class="focus-visible:ring-ring/50 flex w-full items-center gap-2 p-3 text-start text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-inset"
              >
                <FoldChevron />
                <span class="min-w-0 flex-1 font-medium">
                  {DEDUCTION_LABELS[group.type]}
                  {#if mixedCurrencies}
                    <span class="text-muted-foreground">
                      ({group.currency})
                    </span>
                  {/if}
                </span>
                <Amount
                  value={group.total}
                  currency={group.currency}
                  class="font-semibold"
                />
              </Collapsible.Trigger>
              <Collapsible.Content>
                <ul class="grid grid-cols-[minmax(0,1fr)] gap-1 px-3 ps-9 pb-3">
                  {#each group.lines as line (line.key)}
                    <li class="flex items-center justify-between gap-2 text-sm">
                      <span class="min-w-0 break-words">
                        {prefs.date(line.date)}
                        {#if line.label}· {line.label}{/if}
                        {#if line.explicitYear}
                          <span class="text-muted-foreground text-xs">
                            · year set by hand
                          </span>
                        {/if}
                        {#if line.transactionId && splitPayments.has(line.transactionId)}
                          <span class="text-muted-foreground text-xs">
                            · split payment
                          </span>
                        {/if}
                      </span>
                      <span class="flex shrink-0 items-center gap-1">
                        <Amount value={line.amount} currency={line.currency} />
                        {#if line.transactionId}
                          <form
                            method="POST"
                            action="?/excludeDeduction"
                            use:enhance={action}
                          >
                            <input
                              type="hidden"
                              name="transactionId"
                              value={line.transactionId}
                            />
                            <Button
                              type="submit"
                              variant="ghost"
                              size="icon"
                              aria-label={splitPayments.has(line.transactionId)
                                ? "Leaves out the whole payment"
                                : "Leave this payment out of the deductions"}
                              title={splitPayments.has(line.transactionId)
                                ? "Leaves out the whole payment"
                                : "Leave out"}
                            >
                              <XIcon />
                            </Button>
                          </form>
                        {/if}
                      </span>
                    </li>
                  {/each}
                </ul>
              </Collapsible.Content>
            </Collapsible.Root>
            {#if group.type === "pillar_3a" && group.currency === PILLAR_3A_CURRENCY && pillar3a}
              <div class="px-3 ps-9 pb-3">{@render pillar3aNote()}</div>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if pillar3a && !hasPillar3aGroup}
      <div class="grid gap-1 rounded-lg border p-3">
        <p class="text-sm font-medium">
          Pillar 3a: nothing to deduct for {summary.year} yet
        </p>
        {@render pillar3aNote()}
      </div>
    {/if}

    {#if summary.excluded.length > 0}
      <Collapsible.Root>
        <Collapsible.Trigger>
          {#snippet child({ props })}
            <Button {...props} variant="ghost" size="sm">
              <FoldChevron />
              Left out ({summary.excluded.length})
            </Button>
          {/snippet}
        </Collapsible.Trigger>
        <Collapsible.Content>
          <ul class="grid grid-cols-[minmax(0,1fr)] gap-1 ps-3 pt-2">
            {#each summary.excluded as line (line.key)}
              <li
                class="text-muted-foreground flex items-center justify-between gap-2 text-sm"
              >
                <span class="min-w-0 break-words">
                  {prefs.date(line.date)}
                  {#if line.label}· {line.label}{/if}
                  · {DEDUCTION_LABELS[line.type]}
                </span>
                <span class="flex shrink-0 items-center gap-1">
                  <Amount value={line.amount} currency={line.currency} />
                  <form
                    method="POST"
                    action="?/includeDeduction"
                    use:enhance={action}
                  >
                    <input
                      type="hidden"
                      name="transactionId"
                      value={line.transactionId}
                    />
                    <Button
                      type="submit"
                      variant="ghost"
                      size="icon"
                      aria-label={splitPayments.has(line.transactionId!)
                        ? "Counts the whole payment again"
                        : "Count this payment as a deduction again"}
                      title={splitPayments.has(line.transactionId!)
                        ? "Counts the whole payment again"
                        : "Count again"}
                    >
                      <UndoIcon />
                    </Button>
                  </form>
                </span>
              </li>
            {/each}
          </ul>
        </Collapsible.Content>
      </Collapsible.Root>
    {/if}
  </Card.Content>
</Card.Root>

<Collapsible.Root bind:open={mappingOpen} class="bg-card rounded-lg border">
  <Collapsible.Trigger
    class="focus-visible:ring-ring/50 flex w-full items-center gap-2 rounded-lg p-4 text-start text-sm font-semibold outline-none focus-visible:ring-[3px]"
  >
    <FoldChevron />
    Which categories count
  </Collapsible.Trigger>
  <Collapsible.Content class="grid grid-cols-[minmax(0,1fr)] gap-3 px-4 pb-4">
    <p class="text-muted-foreground text-sm">
      Choose a deduction type per category. Subcategories follow their parent
      unless you set their own. Refunds reduce the total. A payment counts for
      the year you set on it, otherwise the year it was booked.
    </p>
    {#if mappings.length === 0}
      <p class="text-sm">
        No categories yet.
        <a
          class="underline underline-offset-2"
          href={resolve("/(app)/settings/categories")}
        >
          Create categories
        </a> first.
      </p>
    {:else}
      <ul class="grid gap-2">
        {#each mappings as m (m.categoryId)}
          <li
            class="flex flex-wrap items-center justify-between gap-2 {m.parentId
              ? 'pl-6'
              : ''}"
          >
            <span class="text-sm">{m.name}</span>
            <form
              method="POST"
              action="?/setDeduction"
              use:enhance={action}
              onchange={(e) => e.currentTarget.requestSubmit()}
            >
              <input type="hidden" name="categoryId" value={m.categoryId} />
              <NativeSelect.Root
                name="deductionType"
                value={m.own ?? ""}
                aria-label="Deduction type for {m.name}"
              >
                <NativeSelect.Option value="">
                  {m.inherited && m.effective
                    ? `Inherited: ${DEDUCTION_LABELS[m.effective]}`
                    : "Not a deduction"}
                </NativeSelect.Option>
                {#each DEDUCTION_TYPES as type (type)}
                  <NativeSelect.Option value={type}>
                    {DEDUCTION_LABELS[type]}
                  </NativeSelect.Option>
                {/each}
              </NativeSelect.Root>
            </form>
          </li>
        {/each}
      </ul>
    {/if}
  </Collapsible.Content>
</Collapsible.Root>
