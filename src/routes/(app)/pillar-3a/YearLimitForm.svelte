<script lang="ts">
  import { enhance } from "$app/forms";
  import { untrack } from "svelte";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormField from "$lib/components/FormField.svelte";
  import { minorToInput } from "$lib/amount-input";
  import type { FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import { PILLAR_3A_CURRENCY } from "$lib/pillar-3a";
  import {
    PILLAR_3A_DEDUCTIONS,
    PILLAR_3A_DEDUCTION_LABELS,
    type Pillar3aDeduction,
  } from "$lib/pillar-3a-types";
  import type { Pillar3aYearOverview } from "$lib/server/pillar3a";

  let { row }: { row: Pillar3aYearOverview } = $props();

  const uid = $props.id();
  const currency = PILLAR_3A_CURRENCY;
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
  // svelte-ignore state_referenced_locally
  let deduction = $state<Pillar3aDeduction>(row.deduction);

  $effect(() => {
    const next = row.deduction;
    untrack(() => (deduction = next));
  });
</script>

<form
  method="POST"
  action="?/setYear"
  class="grid max-w-md gap-3 [&_[data-slot=native-select-wrapper]]:w-full"
  use:enhance={submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => (errors = e),
    knownFields: ["deduction", "earnedIncome"],
    successMessage: `Limit for ${row.year} saved`,
  })}
>
  <input type="hidden" name="year" value={row.year} />
  <FormField
    label="Which limit applies in {row.year}?"
    for="{uid}-deduction"
    errors={errors.deduction}
    class="min-w-0"
  >
    <NativeSelect.Root
      id="{uid}-deduction"
      name="deduction"
      bind:value={deduction}
      class="w-full"
    >
      {#each PILLAR_3A_DEDUCTIONS as d (d)}
        <NativeSelect.Option value={d}>
          {PILLAR_3A_DEDUCTION_LABELS[d]}
        </NativeSelect.Option>
      {/each}
    </NativeSelect.Root>
  </FormField>
  {#if deduction === "large"}
    <FormField
      label="Net earned income ({currency})"
      for="{uid}-income"
      errors={errors.earnedIncome}
    >
      <Input
        id="{uid}-income"
        name="earnedIncome"
        inputmode="decimal"
        autocomplete="off"
        class="text-end tabular-nums"
        placeholder="0.00"
        value={row.earnedIncome !== null
          ? minorToInput(row.earnedIncome, currency)
          : ""}
        aria-invalid={!!errors.earnedIncome}
      />
    </FormField>
  {/if}
  <Button type="submit" variant="outline" class="w-fit" disabled={pending}>
    {#if pending}<Spinner />{/if}
    Save
  </Button>
  {#if errors.form?.length}
    <p class="text-destructive text-sm" role="alert">
      {errors.form.join(" ")}
    </p>
  {/if}
  {#if row.settingInherited && !pending}
    <p class="text-muted-foreground text-xs">
      Carried over from the previous year until you save.
    </p>
  {/if}
</form>
