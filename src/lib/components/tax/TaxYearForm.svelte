<script lang="ts">
  import { enhance } from "$app/forms";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Textarea } from "$lib/components/ui/textarea";
  import { Spinner } from "$lib/components/ui/spinner";
  import FormAlert from "$lib/components/app/form-alert.svelte";
  import FormField from "$lib/components/FormField.svelte";
  import { minorToInput } from "$lib/amount-input";
  import { formError, type FormErrors } from "$lib/form-errors";
  import { submitHandler } from "$lib/form-submit";
  import type { Minor } from "$lib/money";

  let {
    action,
    year = null,
    initialYear = null,
    authority = null,
    currency,
    assessedTotal = null,
    notes = null,
    submitLabel,
    successMessage,
    onSuccess,
  }: {
    action: string;
    /** Fixed when editing an existing year; editable when creating one. */
    year?: number | null;
    /** Suggested value for a new year. */
    initialYear?: number | null;
    authority?: string | null;
    currency: string;
    assessedTotal?: Minor | null;
    notes?: string | null;
    submitLabel: string;
    successMessage?: string;
    onSuccess?: () => void;
  } = $props();

  const uid = $props.id();
  let pending = $state(false);
  let errors = $state<NonNullable<FormErrors>>({});
</script>

<form
  method="POST"
  {action}
  class="grid grid-cols-[minmax(0,1fr)] gap-4"
  use:enhance={submitHandler({
    setPending: (v) => (pending = v),
    setErrors: (e) => (errors = e),
    knownFields: ["year", "authority", "currency", "assessedTotal", "notes"],
    successMessage,
    onSuccess: () => onSuccess?.(),
  })}
>
  <FormAlert message={formError(errors)} />
  {#if year === null}
    <FormField label="Tax year" for="{uid}-year" errors={errors.year}>
      <Input
        id="{uid}-year"
        name="year"
        inputmode="numeric"
        maxlength={4}
        required
        class="tabular-nums"
        placeholder="2025"
        value={initialYear ?? ""}
        aria-invalid={!!errors.year}
      />
    </FormField>
  {:else}
    <input type="hidden" name="year" value={year} />
  {/if}
  <FormField label="Tax office" for="{uid}-authority" errors={errors.authority}>
    <Input
      id="{uid}-authority"
      name="authority"
      maxlength={140}
      placeholder="Name of the tax office"
      value={authority ?? ""}
      aria-invalid={!!errors.authority}
    />
  </FormField>
  <div class="grid grid-cols-[minmax(0,1fr)_7rem] gap-4">
    <FormField
      label="Final tax amount"
      for="{uid}-assessed"
      errors={errors.assessedTotal}
      hint="From the final tax bill (assessment). Leave empty until you have it."
    >
      <Input
        id="{uid}-assessed"
        name="assessedTotal"
        inputmode="decimal"
        class="text-end tabular-nums"
        placeholder="0.00"
        value={assessedTotal === null
          ? ""
          : minorToInput(assessedTotal, currency)}
        aria-invalid={!!errors.assessedTotal}
      />
    </FormField>
    <FormField label="Currency" for="{uid}-currency" errors={errors.currency}>
      <Input
        id="{uid}-currency"
        name="currency"
        maxlength={3}
        required
        class="font-mono uppercase"
        value={currency}
        aria-invalid={!!errors.currency}
      />
    </FormField>
  </div>
  <FormField label="Notes (optional)" for="{uid}-notes" errors={errors.notes}>
    <Textarea
      id="{uid}-notes"
      name="notes"
      rows={2}
      maxlength={2000}
      value={notes ?? ""}
      aria-invalid={!!errors.notes}
    />
  </FormField>
  <Button type="submit" disabled={pending} class="sm:justify-self-end">
    {#if pending}<Spinner />{/if}
    {submitLabel}
  </Button>
</form>
