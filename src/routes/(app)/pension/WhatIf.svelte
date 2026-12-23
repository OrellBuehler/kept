<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import Amount from "$lib/components/Amount.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { formatShare, type Minor } from "$lib/money";
  import { PENSION_CURRENCY } from "$lib/pension";
  import type { PensionWarning } from "$lib/pension-types";
  import { lumpOptions, type Picked } from "./view";
  import { PENSION_WARNING_TEXTS } from "./texts";

  let {
    choice,
    ages,
    showLump,
    maxBuyIn,
    buyInError,
    buyInCapped,
    note,
    warnings,
    changed,
    onPick,
    onReset,
  }: {
    choice: Required<Picked>;
    ages: number[];
    /** Only a yearly pension can be exchanged for a lump sum. */
    showLump: boolean;
    maxBuyIn: Minor | null;
    buyInError: string | null;
    buyInCapped: boolean;
    /** Why there is no age to choose. */
    note: string | null;
    warnings: PensionWarning[];
    changed: boolean;
    onPick: (change: Picked) => void;
    onReset: () => void;
  } = $props();

  const uid = $props.id();
</script>

<Card.Root>
  <Card.Header class="flex flex-wrap items-center justify-between gap-2">
    <Card.Title><h2>What if</h2></Card.Title>
    {#if changed}
      <Button variant="link" class="h-auto p-0" onclick={onReset}>Reset</Button>
    {/if}
  </Card.Header>
  <Card.Content class="grid grid-cols-[minmax(0,1fr)] gap-4">
    <div
      class="grid grid-cols-[minmax(0,1fr)] gap-4 empty:hidden sm:grid-cols-3 [&_[data-slot=native-select-wrapper]]:w-full"
    >
      {#if ages.length > 1}
        <FormField label="Retirement age" for="{uid}-age">
          <NativeSelect.Root
            id="{uid}-age"
            class="max-sm:h-10"
            value={String(choice.age)}
            onchange={(e) => onPick({ age: Number(e.currentTarget.value) })}
          >
            {#each ages as age (age)}
              <NativeSelect.Option value={String(age)}>
                {age}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>
      {/if}
      {#if showLump}
        <FormField
          label="Take as a lump sum"
          for="{uid}-lump"
          hint={choice.lumpBps > 0
            ? "A quarter is always possible for the mandatory part; more depends on your fund, which may want to know years ahead."
            : undefined}
        >
          <NativeSelect.Root
            id="{uid}-lump"
            class="max-sm:h-10"
            value={String(choice.lumpBps)}
            onchange={(e) => onPick({ lumpBps: Number(e.currentTarget.value) })}
          >
            {#each lumpOptions(choice.lumpBps) as bps (bps)}
              <NativeSelect.Option value={String(bps)}>
                {bps === 0 ? "Nothing" : formatShare(bps)}
              </NativeSelect.Option>
            {/each}
          </NativeSelect.Root>
        </FormField>
      {/if}
      {#if maxBuyIn !== null}
        <div class="grid content-start gap-1.5">
          <FormField
            label="One-off buy-in now"
            for="{uid}-buyin"
            errors={buyInError ? [buyInError] : undefined}
          >
            <Input
              id="{uid}-buyin"
              inputmode="decimal"
              autocomplete="off"
              class="tabular-nums max-sm:h-10"
              placeholder="0"
              value={choice.buyIn}
              oninput={(e) => onPick({ buyIn: e.currentTarget.value })}
              aria-invalid={!!buyInError}
              aria-describedby="{uid}-buyin-max"
            />
          </FormField>
          <p class="text-muted-foreground text-xs" id="{uid}-buyin-max">
            {buyInCapped ? "Counted up to the maximum of" : "Up to"}
            <Amount value={maxBuyIn} currency={PENSION_CURRENCY} />
          </p>
        </div>
      {/if}
    </div>
    {#if note}
      <p class="text-muted-foreground text-sm">{note}</p>
    {/if}
    {#if warnings.length > 0}
      <ul class="grid gap-1 text-sm">
        {#each warnings as code (code)}
          <li>{PENSION_WARNING_TEXTS[code]}</li>
        {/each}
      </ul>
    {/if}
  </Card.Content>
</Card.Root>
